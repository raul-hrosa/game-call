// Package admin protege e serve a área do administrador: login por senha,
// token curto e as consultas do histórico.
package admin

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"videocall/internal/config"
	"videocall/internal/metrics"
)

const (
	tokenTTL      = time.Hour
	maxLoginBytes = 1024
	roleAdmin     = "admin"
)

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// NewLoginHandler devolve o handler de POST /api/admin/login: confere a senha
// de administrador e devolve um token de 1 hora.
func NewLoginHandler(cfg config.Config, m *metrics.Metrics) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "Método não permitido.")
			return
		}
		var req struct {
			Password string `json:"password"`
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxLoginBytes)
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			m.AdminLogin(metrics.ResultFailure)
			writeError(w, http.StatusBadRequest, "Requisição inválida.")
			return
		}
		// compara os hashes: ConstantTimeCompare sozinho vaza o tamanho da senha
		got, want := sha256.Sum256([]byte(req.Password)), sha256.Sum256([]byte(cfg.AdminPassword))
		if subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
			m.AdminLogin(metrics.ResultFailure)
			writeError(w, http.StatusUnauthorized, "Senha incorreta.")
			return
		}
		now := time.Now()
		tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
			"role": roleAdmin, "iat": now.Unix(), "exp": now.Add(tokenTTL).Unix(),
		}).SignedString([]byte(cfg.AdminJWTSecret))
		if err != nil {
			writeError(w, http.StatusInternalServerError, "Erro interno.")
			return
		}
		m.AdminLogin(metrics.ResultSuccess)
		writeJSON(w, http.StatusOK, map[string]string{"token": tok})
	})
}

// RequireAdmin deixa passar só quem manda um token de administrador válido:
// HS256, assinado com ADMIN_JWT_SECRET, com validade e papel "admin". Tokens
// da sala (assinados com outro segredo) não servem.
func RequireAdmin(cfg config.Config, next http.Handler) http.Handler {
	key := []byte(cfg.AdminJWTSecret)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || raw == "" {
			writeError(w, http.StatusUnauthorized, "Faça login.")
			return
		}
		claims := jwt.MapClaims{}
		_, err := jwt.ParseWithClaims(raw, claims,
			func(*jwt.Token) (any, error) { return key, nil },
			jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired())
		if err != nil || claims["role"] != roleAdmin {
			writeError(w, http.StatusUnauthorized, "Sessão inválida ou expirada.")
			return
		}
		next.ServeHTTP(w, r)
	})
}
