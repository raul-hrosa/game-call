package ingest

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/livekit/protocol/auth"

	"videocall/internal/config"
	"videocall/internal/httpx"
	"videocall/internal/metrics"
	"videocall/internal/store"
)

const (
	maxEventsBody   = 16 << 10
	maxBatch        = 20
	maxDetailBytes  = 512
	maxIDLen        = 64
	eventsPerMinute = 120
	clockPast       = 24 * time.Hour
	clockFuture     = 5 * time.Minute
)

// browserTypes são os únicos eventos que o navegador pode relatar.
var browserTypes = map[string]bool{
	"reconnecting":       true,
	"reconnected":        true,
	"connection_quality": true,
	"media_error":        true,
	"device_changed":     true,
}

type eventsRequest struct {
	Events []struct {
		ID     string          `json:"id"`
		Type   string          `json:"type"`
		At     int64           `json:"at"` // ms Unix, relógio do navegador
		Detail json.RawMessage `json:"detail"`
	} `json:"events"`
}

// NewEventsHandler devolve o handler de POST /api/events. A credencial é o
// mesmo token de sala que o /api/token emitiu; a identidade vem dele, nunca do
// corpo. O lote é validado inteiro antes de gravar qualquer evento.
func NewEventsHandler(cfg config.Config, st *store.Store, q Enqueuer, log *slog.Logger, m *metrics.Metrics) http.Handler {
	limiter := httpx.NewLimiter(eventsPerMinute)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "Método não permitido.")
			return
		}
		identity, status := identityFromToken(cfg, r)
		if status != 0 {
			m.BrowserBatchRejected(metrics.ReasonAuth)
			writeError(w, status, "Token inválido.")
			return
		}
		if !limiter.Allow(identity) {
			m.BrowserBatchRejected(metrics.ReasonRateLimited)
			writeError(w, http.StatusTooManyRequests, "Muitos eventos. Aguarde um minuto.")
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, maxEventsBody)
		var req eventsRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			m.BrowserBatchRejected(metrics.ReasonInvalid)
			writeError(w, http.StatusBadRequest, "Requisição inválida.")
			return
		}
		if len(req.Events) == 0 || len(req.Events) > maxBatch {
			m.BrowserBatchRejected(metrics.ReasonInvalid)
			writeError(w, http.StatusBadRequest, "O lote deve ter de 1 a 20 eventos.")
			return
		}
		now := time.Now()
		raws := make([]store.RawEvent, 0, len(req.Events))
		for _, e := range req.Events {
			detail := bytes.TrimSpace(e.Detail)
			if len(detail) == 0 || bytes.Equal(detail, []byte("null")) {
				detail = []byte("{}")
			}
			if e.ID == "" || len(e.ID) > maxIDLen || !browserTypes[e.Type] ||
				len(detail) > maxDetailBytes || detail[0] != '{' {
				m.BrowserBatchRejected(metrics.ReasonInvalid)
				writeError(w, http.StatusBadRequest, "Evento inválido.")
				return
			}
			occurred := time.UnixMilli(e.At)
			if occurred.Before(now.Add(-clockPast)) || occurred.After(now.Add(clockFuture)) {
				occurred = now // relógio do navegador fora de faixa: vale a hora do servidor
			}
			raws = append(raws, store.RawEvent{
				Source: "browser", DedupKey: "b:" + identity + ":" + e.ID, Type: e.Type,
				Identity: identity, OccurredAt: occurred, ReceivedAt: now, Payload: detail,
			})
		}
		for _, raw := range raws {
			id, inserted, err := st.InsertRaw(r.Context(), raw)
			if err != nil {
				log.Error("gravar evento do navegador", "err", err, "type", raw.Type)
				writeError(w, http.StatusInternalServerError, "Erro interno.")
				return
			}
			if inserted {
				m.BrowserEvent(raw.Type, metrics.ResultStored)
				q.Enqueue(id)
			} else {
				m.BrowserEvent(raw.Type, metrics.ResultDuplicate)
			}
		}
		w.WriteHeader(http.StatusAccepted)
	})
}

// identityFromToken valida o Bearer token da sala. Devolve a identidade, ou um
// status de erro (401 token ruim, 403 token de outra sala).
func identityFromToken(cfg config.Config, r *http.Request) (string, int) {
	h := r.Header.Get("Authorization")
	raw, ok := strings.CutPrefix(h, "Bearer ")
	if !ok || raw == "" {
		return "", http.StatusUnauthorized
	}
	v, err := auth.ParseAPIToken(raw)
	if err != nil || v.APIKey() != cfg.APIKey {
		return "", http.StatusUnauthorized
	}
	_, claims, err := v.Verify(cfg.APISecret)
	if err != nil || v.Identity() == "" {
		return "", http.StatusUnauthorized
	}
	if claims.Video == nil || claims.Video.Room != cfg.RoomName {
		return "", http.StatusForbidden
	}
	return v.Identity(), 0
}

func writeError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
