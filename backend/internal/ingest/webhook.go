// Package ingest recebe eventos de fora (webhooks do LiveKit e relatos do
// navegador), grava-os na caixa de saída e avisa o worker.
package ingest

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/livekit/protocol/auth"
	"github.com/livekit/protocol/webhook"

	"videocall/internal/config"
	"videocall/internal/metrics"
	"videocall/internal/store"
)

const maxWebhookBytes = 64 << 10

// Enqueuer é a fila que recebe o id de cada evento novo (satisfeita por *worker.Queue).
type Enqueuer interface{ Enqueue(id int64) bool }

// livekitTypes são os eventos do LiveKit que viram sessão; os demais são ignorados.
var livekitTypes = map[string]bool{
	"participant_joined":             true,
	"participant_left":               true,
	"participant_connection_aborted": true,
}

// NewWebhookHandler devolve o handler de POST /api/livekit/webhook. A
// autenticação é a assinatura do LiveKit; por isso o endpoint não tem CORS.
// Se o banco falhar responde 500, para o LiveKit tentar de novo.
func NewWebhookHandler(cfg config.Config, st *store.Store, q Enqueuer, log *slog.Logger, m *metrics.Metrics) http.Handler {
	keys := auth.NewSimpleKeyProvider(cfg.APIKey, cfg.APISecret)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "método não permitido", http.StatusMethodNotAllowed)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxWebhookBytes)
		ev, err := webhook.ReceiveWebhookEvent(r, keys)
		if err != nil {
			log.Warn("webhook recusado", "err", err)
			m.WebhookEvent("", metrics.ResultRejected) // sem assinatura válida o tipo não é confiável
			http.Error(w, "assinatura inválida", http.StatusUnauthorized)
			return
		}
		p := ev.GetParticipant()
		roomName := ev.GetRoom().GetName()
		if !livekitTypes[ev.GetEvent()] || p == nil || roomName == "" {
			m.WebhookEvent(ev.GetEvent(), metrics.ResultIgnored)
			w.WriteHeader(http.StatusOK) // não é para nós; 200 evita reenvio
			return
		}
		known, err := st.RoomExists(r.Context(), roomName)
		if err != nil {
			log.Error("consultar sala do webhook", "err", err)
			http.Error(w, "erro interno", http.StatusInternalServerError)
			return
		}
		if !known {
			m.WebhookEvent(ev.GetEvent(), metrics.ResultIgnored) // sala que não é nossa (ou já apagada)
			w.WriteHeader(http.StatusOK)
			return
		}

		key := ev.GetId()
		if key == "" {
			key = fmt.Sprintf("%s|%s|%d", ev.GetEvent(), p.GetSid(), ev.GetCreatedAt())
		}
		now := time.Now()
		occurred := now
		if ev.GetCreatedAt() > 0 {
			occurred = time.Unix(ev.GetCreatedAt(), 0)
		}
		joinedMs := p.GetJoinedAtMs()
		if joinedMs == 0 {
			joinedMs = p.GetJoinedAt() * 1000
		}
		payload, _ := json.Marshal(map[string]any{"name": p.GetName(), "joined_at": joinedMs, "room": roomName})

		id, inserted, err := st.InsertRaw(r.Context(), store.RawEvent{
			Source: "livekit", DedupKey: "lk:" + key, Type: ev.GetEvent(),
			Identity: p.GetIdentity(), ParticipantSID: p.GetSid(),
			OccurredAt: occurred, ReceivedAt: now, Payload: payload,
		})
		if err != nil {
			log.Error("gravar webhook", "err", err, "type", ev.GetEvent())
			http.Error(w, "erro interno", http.StatusInternalServerError)
			return
		}
		if inserted {
			m.WebhookEvent(ev.GetEvent(), metrics.ResultStored)
			q.Enqueue(id) // se a fila estiver cheia, a varredura pega depois
		} else {
			m.WebhookEvent(ev.GetEvent(), metrics.ResultDuplicate)
		}
		w.WriteHeader(http.StatusOK)
	})
}
