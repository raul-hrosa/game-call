package admin

import (
	"encoding/json"
	"net/http"
	"strconv"

	"videocall/internal/store"
)

const (
	defaultLimit = 50
	maxLimit     = 200
)

type sessionJSON struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Room        string `json:"room"`
	Identity    string `json:"identity"`
	JoinedAt    int64  `json:"joined_at"` // ms Unix
	LeftAt      *int64 `json:"left_at"`   // ms Unix; null = em andamento
	EndReason   string `json:"end_reason"`
	Reconnects  int    `json:"reconnects"`
	MediaErrors int    `json:"media_errors"`
}

// NewSessionsHandler devolve o handler de GET /api/admin/sessions
// (?before=<id>&limit=<n>), das mais novas para as mais antigas.
func NewSessionsHandler(st *store.Store) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeError(w, http.StatusMethodNotAllowed, "Método não permitido.")
			return
		}
		limit, before := defaultLimit, int64(0)
		if v := r.URL.Query().Get("limit"); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > maxLimit {
				writeError(w, http.StatusBadRequest, "limit deve ser de 1 a 200.")
				return
			}
			limit = n
		}
		if v := r.URL.Query().Get("before"); v != "" {
			n, err := strconv.ParseInt(v, 10, 64)
			if err != nil || n < 0 {
				writeError(w, http.StatusBadRequest, "before inválido.")
				return
			}
			before = n
		}
		// pede uma a mais só para saber se existe próxima página
		list, err := st.ListSessions(r.Context(), before, limit+1)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "Erro interno.")
			return
		}
		var next *int64
		if len(list) > limit {
			list = list[:limit]
			last := list[len(list)-1].ID
			next = &last
		}
		out := make([]sessionJSON, 0, len(list))
		for _, s := range list {
			j := sessionJSON{
				ID: s.ID, Name: s.Name, Room: s.Room, Identity: s.Identity, JoinedAt: s.JoinedAt.UnixMilli(),
				EndReason: s.EndReason, Reconnects: s.Reconnects, MediaErrors: s.MediaErrors,
			}
			if s.LeftAt != nil {
				ms := s.LeftAt.UnixMilli()
				j.LeftAt = &ms
			}
			out = append(out, j)
		}
		writeJSON(w, http.StatusOK, map[string]any{"sessions": out, "next_before": next})
	})
}

// NewSessionEventsHandler devolve o handler de GET /api/admin/sessions/{id}/events;
// o id vem de r.PathValue, então precisa ser montado num ServeMux com esse padrão.
func NewSessionEventsHandler(st *store.Store) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeError(w, http.StatusMethodNotAllowed, "Método não permitido.")
			return
		}
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id < 1 {
			writeError(w, http.StatusBadRequest, "id inválido.")
			return
		}
		evs, err := st.ListSessionEvents(r.Context(), id)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "Erro interno.")
			return
		}
		type eventJSON struct {
			Type   string          `json:"type"`
			At     int64           `json:"at"` // ms Unix
			Detail json.RawMessage `json:"detail"`
		}
		out := make([]eventJSON, 0, len(evs))
		for _, e := range evs {
			detail := json.RawMessage(e.Detail)
			if len(detail) == 0 || !json.Valid(detail) {
				detail = json.RawMessage(`{}`)
			}
			out = append(out, eventJSON{Type: e.Type, At: e.OccurredAt.UnixMilli(), Detail: detail})
		}
		writeJSON(w, http.StatusOK, map[string]any{"events": out})
	})
}
