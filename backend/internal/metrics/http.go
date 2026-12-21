package metrics

import (
	"net/http"
	"time"
)

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

// HTTP mede cada requisição que passa por next. A rota é o padrão do mux, lido
// depois que o handler roda (o mux o grava na própria requisição); sem padrão
// vira "unmatched", então o caminho cru nunca chega a um rótulo.
func HTTP(m *Metrics, next http.Handler) http.Handler {
	if m == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)
		m.ObserveHTTP(r.Pattern, r.Method, sw.status, time.Since(start))
	})
}
