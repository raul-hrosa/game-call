// Package httpx reúne middlewares HTTP: CORS, limite de requisições e log.
package httpx

import (
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// CORS libera apenas allowedOrigin e responde ao preflight sem chamar next.
func CORS(allowedOrigin string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Origin") == allowedOrigin {
			h := w.Header()
			h.Set("Access-Control-Allow-Origin", allowedOrigin)
			h.Set("Vary", "Origin")
			if r.Method == http.MethodOptions {
				h.Set("Access-Control-Allow-Methods", "GET, POST, PATCH, DELETE, OPTIONS")
				h.Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

type visitor struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

// Limiter permite perMinute eventos por minuto para cada chave. Entradas
// ociosas são varridas de forma preguiçosa, sem goroutine.
type Limiter struct {
	perMinute int
	mu        sync.Mutex
	visitors  map[string]*visitor
	lastSweep time.Time
}

func NewLimiter(perMinute int) *Limiter {
	return &Limiter{perMinute: perMinute, visitors: map[string]*visitor{}, lastSweep: time.Now()}
}

// Allow diz se key ainda pode fazer uma requisição agora.
func (l *Limiter) Allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if now.Sub(l.lastSweep) > 5*time.Minute {
		for k, v := range l.visitors {
			if now.Sub(v.lastSeen) > 10*time.Minute {
				delete(l.visitors, k)
			}
		}
		l.lastSweep = now
	}
	v, ok := l.visitors[key]
	if !ok {
		v = &visitor{limiter: rate.NewLimiter(rate.Limit(float64(l.perMinute)/60), l.perMinute)}
		l.visitors[key] = v
	}
	v.lastSeen = now
	return v.limiter.Allow()
}

// RateLimit permite perMinute requisições por minuto por IP (host de
// RemoteAddr) e responde 429 acima disso.
func RateLimit(perMinute int, next http.Handler) http.Handler {
	return rateLimit(perMinute, remoteIP, next)
}

// RateLimitBehindProxy é o RateLimit para quando há um proxy seu na frente
// (Caddy): o IP vem do último valor de X-Forwarded-For, o que o proxy
// acrescentou. Sem proxy, qualquer cliente forjaria o cabeçalho e fugiria do
// limite; por isso só se usa com TRUST_PROXY=true.
func RateLimitBehindProxy(perMinute int, next http.Handler) http.Handler {
	return rateLimit(perMinute, func(r *http.Request) string {
		parts := strings.Split(r.Header.Get("X-Forwarded-For"), ",")
		if last := strings.TrimSpace(parts[len(parts)-1]); last != "" {
			return last
		}
		return remoteIP(r)
	}, next)
}

func remoteIP(r *http.Request) string {
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return ip
}

func rateLimit(perMinute int, key func(*http.Request) string, next http.Handler) http.Handler {
	l := NewLimiter(perMinute)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !l.Allow(key(r)) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":"Muitas tentativas. Aguarde um minuto."}`))
			return
		}
		next.ServeHTTP(w, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

// Logging registra método, caminho (sem query), status e duração de cada
// requisição. Nunca registra cabeçalhos, corpo, query nem IP.
func Logging(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)
		log.Info("http", "method", r.Method, "path", r.URL.Path, "status", sw.status,
			"duration_ms", time.Since(start).Milliseconds())
		if sw.status >= http.StatusInternalServerError {
			// Mensagem fixa e sem atributos: o log "http" acima já traz o caminho
			// e o status, e este registro é o que o Sentry recebe.
			log.Error("resposta 500")
		}
	})
}
