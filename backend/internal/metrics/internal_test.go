package metrics_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"videocall/internal/metrics"
)

func getInternal(h http.Handler, method, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec
}

func TestInternal_metricsDevolveORegistro(t *testing.T) {
	reg := metrics.NewRegistry()
	m := metrics.New(reg)
	m.ObserveHTTP("/healthz", "GET", 200, time.Millisecond)
	rec := getInternal(metrics.NewInternalHandler(reg), http.MethodGet, "/metrics")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{"go_goroutines", `videocall_http_requests_total{code="200",method="GET",route="/healthz"} 1`} {
		if !strings.Contains(body, want) {
			t.Errorf("a saída não contém %q", want)
		}
	}
}

func TestInternal_pprof(t *testing.T) {
	h := metrics.NewInternalHandler(metrics.NewRegistry())
	for _, path := range []string{"/debug/pprof/", "/debug/pprof/heap", "/debug/pprof/goroutine?debug=1", "/debug/pprof/cmdline"} {
		if rec := getInternal(h, http.MethodGet, path); rec.Code != http.StatusOK {
			t.Errorf("%s: status %d, quero 200", path, rec.Code)
		}
	}
}

func TestInternal_rotaDesconhecida404(t *testing.T) {
	h := metrics.NewInternalHandler(metrics.NewRegistry())
	for _, path := range []string{"/", "/api/token", "/debug/", "/metrics/extra"} {
		if rec := getInternal(h, http.MethodGet, path); rec.Code != http.StatusNotFound {
			t.Errorf("%s: status %d, quero 404", path, rec.Code)
		}
	}
}

func TestInternal_metricsSoAceitaGET(t *testing.T) {
	h := metrics.NewInternalHandler(metrics.NewRegistry())
	if rec := getInternal(h, http.MethodPost, "/metrics"); rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST /metrics: status %d, quero 405", rec.Code)
	}
}
