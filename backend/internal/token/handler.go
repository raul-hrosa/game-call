// Package token implementa o endpoint que emite tokens de acesso do LiveKit.
package token

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/livekit/protocol/auth"

	"videocall/internal/config"
	"videocall/internal/store"
)

const (
	maxNameRunes = 32
	maxBodyBytes = 1024
	tokenTTL     = 6 * time.Hour
)

type request struct {
	Room     string `json:"room"`
	Name     string `json:"name"`
	Password string `json:"password"`
}

type response struct {
	Token string `json:"token"`
	URL   string `json:"url"`
}

// Rooms busca salas pelo slug (satisfeita por *store.Store).
type Rooms interface {
	GetRoom(ctx context.Context, slug string) (store.Room, error)
}

// Counter diz quantas pessoas estão numa sala agora (satisfeita por *lkroom.Client).
type Counter interface {
	Count(ctx context.Context, room string) (int, error)
}

// NewHandler devolve o handler de POST /api/token: confere a sala, a senha, se a
// sala está aberta e se há vaga, e responde com um token para ela. counter pode
// ser nulo (sem limite de participantes). Sala inexistente e senha errada têm a
// mesma resposta, para não revelar quais salas existem.
func NewHandler(cfg config.Config, rooms Rooms, counter Counter, log *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Método não permitido."})
			return
		}
		var req request
		r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Requisição inválida."})
			return
		}
		room, err := rooms.GetRoom(r.Context(), req.Room)
		if errors.Is(err, store.ErrRoomNotFound) {
			store.BurnPasswordCheck(req.Password)
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Senha incorreta."})
			return
		}
		if err != nil {
			log.Error("buscar sala", "err", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Erro interno."})
			return
		}
		if !room.CheckPassword(req.Password) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Senha incorreta."})
			return
		}
		if !room.Open {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "Esta sala está fechada."})
			return
		}
		if counter != nil && room.MaxParticipants > 0 {
			// se o LiveKit não responder, deixa entrar: sem ele a chamada nem começa
			if n, err := counter.Count(r.Context(), room.Slug); err != nil {
				log.Warn("contar participantes", "room", room.Slug, "err", err)
			} else if n >= room.MaxParticipants {
				writeJSON(w, http.StatusConflict, map[string]string{"error": "A sala está cheia."})
				return
			}
		}
		name := strings.TrimSpace(req.Name)
		if n := utf8.RuneCountInString(name); n < 1 || n > maxNameRunes {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "O nome deve ter de 1 a 32 caracteres."})
			return
		}
		suffix := make([]byte, 4)
		if _, err := rand.Read(suffix); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Erro interno."})
			return
		}
		grant := &auth.VideoGrant{RoomJoin: true, Room: room.Slug}
		grant.SetCanPublish(true)
		grant.SetCanSubscribe(true)
		// o AFK é um atributo do próprio participante
		grant.SetCanUpdateOwnMetadata(true)
		jwt, err := auth.NewAccessToken(cfg.APIKey, cfg.APISecret).
			SetVideoGrant(grant).
			SetIdentity(name + "-" + hex.EncodeToString(suffix)).
			SetName(name).
			SetValidFor(tokenTTL).
			ToJWT()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Erro interno."})
			return
		}
		writeJSON(w, http.StatusOK, response{Token: jwt, URL: cfg.LiveKitURL})
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
