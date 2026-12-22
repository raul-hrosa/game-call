package admin

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"videocall/internal/store"
)

const (
	maxRoomBody     = 2048
	maxRoomNameLen  = 40
	minPasswordLen  = 4
	maxPasswordLen  = 72 // limite do bcrypt, em bytes
	maxParticipants = 1000
)

var slugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{2,39}$`)

// Ender encerra uma sala no LiveKit, derrubando quem está nela (satisfeita por *lkroom.Client).
type Ender interface {
	End(ctx context.Context, room string) error
}

type roomJSON struct {
	Slug            string `json:"slug"`
	Name            string `json:"name"`
	MaxParticipants int    `json:"max_participants"` // 0 = sem limite
	Open            bool   `json:"open"`
	CreatedAt       int64  `json:"created_at"` // ms Unix
	Active          int    `json:"active"`     // sessões abertas
}

func toRoomJSON(r store.Room) roomJSON {
	return roomJSON{
		Slug: r.Slug, Name: r.Name, MaxParticipants: r.MaxParticipants, Open: r.Open,
		CreatedAt: r.CreatedAt.UnixMilli(), Active: r.ActiveSessions,
	}
}

// randomSlug gera um endereço aleatório de 10 caracteres (a-z, 2-7): como o
// link é a porta de entrada, ele não deve ser adivinhável.
func randomSlug() (string, error) {
	const alphabet = "abcdefghijklmnopqrstuvwxyz234567"
	b := make([]byte, 10)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(b), nil
}

func validName(name string) bool {
	n := utf8.RuneCountInString(name)
	return n >= 1 && n <= maxRoomNameLen
}

func validPassword(pw string) bool { return len(pw) >= minPasswordLen && len(pw) <= maxPasswordLen }

// NewRoomsHandler devolve o handler de /api/admin/rooms: GET lista e POST cria.
func NewRoomsHandler(st *store.Store, log *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			rooms, err := st.ListRooms(r.Context())
			if err != nil {
				log.Error("listar salas", "err", err)
				writeError(w, http.StatusInternalServerError, "Erro interno.")
				return
			}
			out := make([]roomJSON, 0, len(rooms))
			for _, room := range rooms {
				out = append(out, toRoomJSON(room))
			}
			writeJSON(w, http.StatusOK, map[string]any{"rooms": out})
		case http.MethodPost:
			createRoom(w, r, st, log)
		default:
			writeError(w, http.StatusMethodNotAllowed, "Método não permitido.")
		}
	})
}

func createRoom(w http.ResponseWriter, r *http.Request, st *store.Store, log *slog.Logger) {
	var req struct {
		Slug            string `json:"slug"`
		Name            string `json:"name"`
		Password        string `json:"password"`
		MaxParticipants int    `json:"max_participants"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxRoomBody)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Requisição inválida.")
		return
	}
	name := strings.TrimSpace(req.Name)
	switch {
	case !validName(name):
		writeError(w, http.StatusBadRequest, "O nome da sala deve ter de 1 a 40 caracteres.")
		return
	case !validPassword(req.Password):
		writeError(w, http.StatusBadRequest, "A senha deve ter de 4 a 72 caracteres.")
		return
	case req.MaxParticipants < 0 || req.MaxParticipants > maxParticipants:
		writeError(w, http.StatusBadRequest, "O limite de participantes deve ser de 0 a 1000.")
		return
	}
	slug := strings.TrimSpace(req.Slug)
	if slug == "" {
		var err error
		if slug, err = randomSlug(); err != nil {
			writeError(w, http.StatusInternalServerError, "Erro interno.")
			return
		}
	} else if !slugRe.MatchString(slug) {
		writeError(w, http.StatusBadRequest, "O endereço deve ter de 3 a 40 letras minúsculas, números ou hifens.")
		return
	}
	room, err := st.CreateRoom(r.Context(), slug, name, req.Password, req.MaxParticipants)
	if errors.Is(err, store.ErrRoomExists) {
		writeError(w, http.StatusConflict, "Já existe uma sala com esse endereço.")
		return
	}
	if err != nil {
		log.Error("criar sala", "err", err)
		writeError(w, http.StatusInternalServerError, "Erro interno.")
		return
	}
	writeJSON(w, http.StatusCreated, toRoomJSON(room))
}

// NewRoomHandler devolve o handler de /api/admin/rooms/{slug}: PATCH muda a
// sala (nome, senha, limite, aberta/fechada) e DELETE a apaga. Fechar a sala
// só bloqueia novas entradas; quem já está dentro continua.
func NewRoomHandler(st *store.Store, ender Ender, log *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		slug := r.PathValue("slug")
		switch r.Method {
		case http.MethodPatch:
			var req struct {
				Name            *string `json:"name"`
				Password        *string `json:"password"`
				MaxParticipants *int    `json:"max_participants"`
				Open            *bool   `json:"open"`
			}
			r.Body = http.MaxBytesReader(w, r.Body, maxRoomBody)
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				writeError(w, http.StatusBadRequest, "Requisição inválida.")
				return
			}
			if req.Name != nil {
				n := strings.TrimSpace(*req.Name)
				if !validName(n) {
					writeError(w, http.StatusBadRequest, "O nome da sala deve ter de 1 a 40 caracteres.")
					return
				}
				req.Name = &n
			}
			if req.Password != nil && !validPassword(*req.Password) {
				writeError(w, http.StatusBadRequest, "A senha deve ter de 4 a 72 caracteres.")
				return
			}
			if req.MaxParticipants != nil && (*req.MaxParticipants < 0 || *req.MaxParticipants > maxParticipants) {
				writeError(w, http.StatusBadRequest, "O limite de participantes deve ser de 0 a 1000.")
				return
			}
			room, err := st.UpdateRoom(r.Context(), slug, store.RoomUpdate{
				Name: req.Name, Password: req.Password, MaxParticipants: req.MaxParticipants, Open: req.Open,
			})
			if roomError(w, err, log) {
				return
			}
			writeJSON(w, http.StatusOK, toRoomJSON(room))
		case http.MethodDelete:
			if _, err := st.GetRoom(r.Context(), slug); roomError(w, err, log) {
				return
			}
			// apaga do banco primeiro: assim ninguém novo entra, e então derruba quem está dentro
			if roomError(w, st.DeleteRoom(r.Context(), slug), log) {
				return
			}
			if err := ender.End(r.Context(), slug); err != nil {
				log.Warn("encerrar sala apagada no LiveKit", "room", slug, "err", err)
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			writeError(w, http.StatusMethodNotAllowed, "Método não permitido.")
		}
	})
}

// NewRoomEndHandler devolve o handler de POST /api/admin/rooms/{slug}/end: fecha
// a sala (ninguém novo entra até ser reaberta) e derruba quem está dentro.
func NewRoomEndHandler(st *store.Store, ender Ender, log *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "Método não permitido.")
			return
		}
		slug := r.PathValue("slug")
		closed := false
		room, err := st.UpdateRoom(r.Context(), slug, store.RoomUpdate{Open: &closed})
		if roomError(w, err, log) {
			return
		}
		if err := ender.End(r.Context(), slug); err != nil {
			log.Error("encerrar sala no LiveKit", "room", slug, "err", err)
			writeError(w, http.StatusBadGateway, "A sala foi fechada, mas não consegui derrubar quem está nela. Tente de novo.")
			return
		}
		writeJSON(w, http.StatusOK, toRoomJSON(room))
	})
}

// roomError responde ao erro de uma operação de sala e diz se havia erro.
func roomError(w http.ResponseWriter, err error, log *slog.Logger) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, store.ErrRoomNotFound):
		writeError(w, http.StatusNotFound, "Sala não encontrada.")
	default:
		log.Error("operação de sala", "err", err)
		writeError(w, http.StatusInternalServerError, "Erro interno.")
	}
	return true
}

// NewPublicRoomHandler devolve o handler de GET /api/rooms/{slug}, aberto a
// qualquer um: dá o nome e se a sala está aberta, para a página de entrada.
func NewPublicRoomHandler(st *store.Store, log *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeError(w, http.StatusMethodNotAllowed, "Método não permitido.")
			return
		}
		room, err := st.GetRoom(r.Context(), r.PathValue("slug"))
		if roomError(w, err, log) {
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"name": room.Name, "open": room.Open})
	})
}
