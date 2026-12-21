package errtrack_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"

	"videocall/internal/errtrack"
	"videocall/internal/errtrack/errtracktest"
	"videocall/internal/metrics"
	"videocall/internal/metrics/metricstest"
)

func TestMiddleware_desligadoSoRepassa(t *testing.T) {
	h := errtrack.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTeapot) }))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != http.StatusTeapot {
		t.Fatalf("status %d", rec.Code)
	}
}

// serveRecovering chama h e devolve o valor do panic que subiu (nil se não subiu).
func serveRecovering(h http.Handler, r *http.Request) (panicked any) {
	defer func() { panicked = recover() }()
	h.ServeHTTP(httptest.NewRecorder(), r)
	return nil
}

func TestMiddleware_panicGeraEventoERelanca(t *testing.T) {
	rec := errtracktest.Enable(t)
	h := errtrack.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { panic("boom") }))
	got := serveRecovering(h, httptest.NewRequest("GET", "/x", nil))
	if got != "boom" {
		t.Fatalf("o panic deveria ter sido relançado, mas recuperei %v", got)
	}
	evs := rec.Events()
	if len(evs) != 1 {
		t.Fatalf("eventos = %d, quero 1", len(evs))
	}
	raw, _ := json.Marshal(evs[0])
	if !strings.Contains(string(raw), "boom") {
		t.Errorf("o evento não cita o panic: %s", raw)
	}
}

func TestMiddleware_eventoSemDadosDaRequisicao(t *testing.T) {
	rec := errtracktest.Enable(t)
	h := errtrack.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { panic("boom") }))
	req := httptest.NewRequest("POST", "/x?senha=1", strings.NewReader(`{"password":"segredo"}`))
	req.Header.Set("Authorization", "Bearer segredo")
	req.Header.Set("Cookie", "a=b")
	serveRecovering(h, req)
	evs := rec.Events()
	if len(evs) != 1 {
		t.Fatalf("eventos = %d", len(evs))
	}
	raw, _ := json.Marshal(evs[0])
	for _, secret := range []string{"segredo", "senha=1", "a=b"} {
		if strings.Contains(string(raw), secret) {
			t.Errorf("o evento vazou %q: %s", secret, raw)
		}
	}
}

func TestMiddleware_requisicaoNormalNaoGeraEvento(t *testing.T) {
	rec := errtracktest.Enable(t)
	for _, code := range []int{200, 404, 500} {
		h := errtrack.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(code) }))
		if got := serveRecovering(h, httptest.NewRequest("GET", "/", nil)); got != nil {
			t.Fatalf("status %d: panic inesperado %v", code, got)
		}
	}
	if n := len(rec.Events()); n != 0 {
		t.Fatalf("eventos = %d, quero 0", n)
	}
}

func TestMiddleware_preservaRotaNasMetricas(t *testing.T) {
	errtracktest.Enable(t)
	reg := prometheus.NewRegistry()
	mux := http.NewServeMux()
	mux.HandleFunc("/b/{id}", func(w http.ResponseWriter, r *http.Request) {})
	h := errtrack.Middleware(metrics.HTTP(metrics.New(reg), mux))
	for _, p := range []string{"/b/1", "/b/2"} {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", p, nil))
	}
	if got := metricstest.Value(t, reg, "videocall_http_requests_total", "route", "/b/{id}"); got != 2 {
		t.Errorf("rota /b/{id} = %v, quero 2", got)
	}
	if got := metricstest.Value(t, reg, "videocall_http_requests_total", "route", "unmatched"); got != 0 {
		t.Errorf("unmatched = %v, quero 0 (o Sentry trocou a requisição e escondeu o Pattern)", got)
	}
}
