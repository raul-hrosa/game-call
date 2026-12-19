// Package token implementa o endpoint que emite tokens de acesso do LiveKit.
package token

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/livekit/protocol/auth"

	"videocall/internal/config"
)

const (
	maxNameRunes = 32
	maxBodyBytes = 1024
	tokenTTL     = 6 * time.Hour
)

type request struct {
	Name     string `json:"name"`
	Password string `json:"password"`
}

type response struct {
	Token string `json:"token"`
	URL   string `json:"url"`
}

// NewHandler devolve o handler de POST /api/token: valida senha e nome e
// responde com um token para a sala fixa de cfg.
func NewHandler(cfg config.Config) http.Handler {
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
		if subtle.ConstantTimeCompare([]byte(req.Password), []byte(cfg.RoomPassword)) != 1 {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Senha incorreta."})
			return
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
		grant := &auth.VideoGrant{RoomJoin: true, Room: cfg.RoomName}
		grant.SetCanPublish(true)
		grant.SetCanSubscribe(true)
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
