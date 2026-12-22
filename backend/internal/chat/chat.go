// Package chat guarda as mensagens do chat de cada sala, para quem entra depois
// ver a conversa. As mensagens viajam entre os navegadores pelo LiveKit; cada
// remetente também as manda para cá. A credencial é o token de sala.
package chat

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"videocall/internal/config"
	"videocall/internal/httpx"
	"videocall/internal/ingest"
	"videocall/internal/store"
)

const (
	maxBody         = 16 << 10
	maxMessageRunes = 2000
	maxIDLen        = 64
	defaultLimit    = 100
	maxLimit        = 200
	postsPerMinute  = 60
)

type messageJSON struct {
	ID       string `json:"id"`
	Identity string `json:"identity"`
	Name     string `json:"name"`
	Message  string `json:"message"`
	At       int64  `json:"at"` // ms Unix, hora do servidor
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// NewHandler devolve o handler de /api/chat: POST guarda uma mensagem da sala do
// token e GET devolve as últimas (?limit=<n>), da mais antiga para a mais nova.
// A sala e o nome do remetente vêm do token, nunca do corpo. O conteúdo das
// mensagens não vai para o log.
func NewHandler(cfg config.Config, st *store.Store, log *slog.Logger) http.Handler {
	limiter := httpx.NewLimiter(postsPerMinute)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "Método não permitido.")
			return
		}
		claims, status := ingest.VerifyRoomToken(r.Context(), cfg, st, r)
		switch status {
		case 0:
		case http.StatusInternalServerError:
			log.Error("chat: consultar sala do token")
			writeError(w, status, "Erro interno.")
			return
		default:
			writeError(w, status, "Token inválido.")
			return
		}
		if r.Method == http.MethodGet {
			list(w, r, st, log, claims)
			return
		}
		if !limiter.Allow(claims.Identity) {
			writeError(w, http.StatusTooManyRequests, "Muitas mensagens. Aguarde um minuto.")
			return
		}
		var req struct {
			ID      string `json:"id"`
			Message string `json:"message"`
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "Requisição inválida.")
			return
		}
		msg := strings.TrimSpace(req.Message)
		if req.ID == "" || len(req.ID) > maxIDLen || msg == "" || utf8.RuneCountInString(msg) > maxMessageRunes {
			writeError(w, http.StatusBadRequest, "Mensagem inválida.")
			return
		}
		name := claims.Name
		if name == "" {
			name = claims.Identity
		}
		err := st.InsertChat(r.Context(), store.ChatMessage{
			MsgID: req.ID, Room: claims.Room, Identity: claims.Identity, Name: name, Message: msg, SentAt: time.Now(),
		})
		if err != nil {
			log.Error("chat: gravar mensagem", "err", err)
			writeError(w, http.StatusInternalServerError, "Erro interno.")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func list(w http.ResponseWriter, r *http.Request, st *store.Store, log *slog.Logger, claims ingest.RoomClaims) {
	limit := defaultLimit
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxLimit {
			writeError(w, http.StatusBadRequest, "limit deve ser de 1 a 200.")
			return
		}
		limit = n
	}
	msgs, err := st.ListChat(r.Context(), claims.Room, limit)
	if err != nil {
		log.Error("chat: listar mensagens", "err", err)
		writeError(w, http.StatusInternalServerError, "Erro interno.")
		return
	}
	out := make([]messageJSON, 0, len(msgs))
	for _, m := range msgs {
		out = append(out, messageJSON{ID: m.MsgID, Identity: m.Identity, Name: m.Name, Message: m.Message, At: m.SentAt.UnixMilli()})
	}
	writeJSON(w, http.StatusOK, map[string]any{"messages": out})
}
