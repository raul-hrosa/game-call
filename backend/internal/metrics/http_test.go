package metrics_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/prometheus/client_golang/prometheus"

	"videocall/internal/metrics"
	"videocall/internal/metrics/metricstest"
)

func novoMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/a", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("/b/{id}", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusCreated) })
	return mux
}

func chamar(h http.Handler, method, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec
}

func TestHTTP_usaOPadraoDaRota(t *testing.T) {
	reg := prometheus.NewRegistry()
	h := metrics.HTTP(metrics.New(reg), novoMux())
	chamar(h, "GET", "/b/123")
	chamar(h, "GET", "/b/999")
	if got := metricstest.Value(t, reg, "videocall_http_requests_total", "route", "/b/{id}", "method", "GET", "code", "201"); got != 2 {
		t.Errorf("série /b/{id} = %v, quero 2", got)
	}
	if n := metricstest.SeriesCount(t, reg, "videocall_http_requests_total"); n != 1 {
		t.Errorf("séries = %d, quero 1 (o id não pode virar rótulo)", n)
	}
}

func TestHTTP_cardinalidadeBaixa(t *testing.T) {
	reg := prometheus.NewRegistry()
	h := metrics.HTTP(metrics.New(reg), novoMux())
	for i := 0; i < 100; i++ {
		chamar(h, "GET", fmt.Sprintf("/nao-existe/%d", i))
	}
	if n := metricstest.SeriesCount(t, reg, "videocall_http_requests_total"); n != 1 {
		t.Errorf("séries = %d, quero 1 (tudo em unmatched)", n)
	}
	if n := metricstest.SeriesCount(t, reg, "videocall_http_request_duration_seconds"); n != 1 {
		t.Errorf("séries do histograma = %d, quero 1", n)
	}
	if got := metricstest.Value(t, reg, "videocall_http_requests_total", "route", "unmatched", "method", "GET", "code", "404"); got != 100 {
		t.Errorf("unmatched/404 = %v, quero 100", got)
	}
}

func TestHTTP_metodoEStatus(t *testing.T) {
	reg := prometheus.NewRegistry()
	h := metrics.HTTP(metrics.New(reg), novoMux())
	chamar(h, "FOO", "/nao-existe")
	if got := metricstest.Value(t, reg, "videocall_http_requests_total", "method", "other", "code", "404"); got != 1 {
		t.Errorf("método estranho = %v, quero 1 em other/404", got)
	}
}

func TestHTTP_statusPadraoEDuracao(t *testing.T) {
	reg := prometheus.NewRegistry()
	mux := http.NewServeMux()
	mux.HandleFunc("/silencioso", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) }) // sem WriteHeader
	h := metrics.HTTP(metrics.New(reg), mux)
	chamar(h, "GET", "/silencioso")
	if got := metricstest.Value(t, reg, "videocall_http_requests_total", "route", "/silencioso", "code", "200"); got != 1 {
		t.Errorf("status implícito = %v, quero 1 em 200", got)
	}
	if got := metricstest.Value(t, reg, "videocall_http_request_duration_seconds", "route", "/silencioso"); got != 1 {
		t.Errorf("observações da duração = %v, quero 1", got)
	}
}

func TestHTTP_metricsNuloSoRepassa(t *testing.T) {
	rec := chamar(metrics.HTTP(nil, novoMux()), "GET", "/a")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
}
