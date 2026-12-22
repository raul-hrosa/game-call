package httpx

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

var ok = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })

func TestCORS_allowedOrigin(t *testing.T) {
	h := CORS("http://app.test", ok)

	req := httptest.NewRequest(http.MethodPost, "/api/token", nil)
	req.Header.Set("Origin", "http://app.test")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "http://app.test" {
		t.Errorf("Allow-Origin = %q", got)
	}

	pre := httptest.NewRequest(http.MethodOptions, "/api/token", nil)
	pre.Header.Set("Origin", "http://app.test")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, pre)
	if rec.Code != http.StatusNoContent {
		t.Errorf("preflight status %d", rec.Code)
	}
	if got := rec.Header().Get("Access-Control-Allow-Methods"); got != "GET, POST, PATCH, DELETE, OPTIONS" {
		t.Errorf("Allow-Methods = %q", got)
	}
	if got := rec.Header().Get("Access-Control-Allow-Headers"); got != "Content-Type, Authorization" {
		t.Errorf("Allow-Headers = %q", got)
	}
}

func TestCORS_otherOrigin(t *testing.T) {
	h := CORS("http://app.test", ok)
	req := httptest.NewRequest(http.MethodPost, "/api/token", nil)
	req.Header.Set("Origin", "http://evil.test")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("não deveria permitir origem estranha, veio %q", got)
	}
}

func TestRateLimit(t *testing.T) {
	h := RateLimit(3, ok)
	call := func(addr string) int {
		req := httptest.NewRequest(http.MethodPost, "/api/token", nil)
		req.RemoteAddr = addr
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	for i := 0; i < 3; i++ {
		if c := call("1.2.3.4:5000"); c != http.StatusOK {
			t.Fatalf("requisição %d: status %d", i+1, c)
		}
	}
	if c := call("1.2.3.4:5001"); c != http.StatusTooManyRequests {
		t.Errorf("4ª requisição: status %d, want 429 (porta diferente, mesmo IP)", c)
	}
	if c := call("5.6.7.8:5000"); c != http.StatusOK {
		t.Errorf("outro IP: status %d, want 200", c)
	}
}

func TestLimiter_porChave(t *testing.T) {
	l := NewLimiter(2)
	if !l.Allow("a") || !l.Allow("a") {
		t.Fatal("as duas primeiras de 'a' deveriam passar")
	}
	if l.Allow("a") {
		t.Error("a terceira de 'a' deveria ser recusada")
	}
	if !l.Allow("b") {
		t.Error("chave 'b' é independente de 'a'")
	}
}

func TestLogging_naoVazaCabecalhosNemQuery(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	h := Logging(log, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTeapot) }))
	req := httptest.NewRequest(http.MethodPost, "/x?token=QUERYSECRETA", strings.NewReader("corpo-secreto"))
	req.Header.Set("Authorization", "Bearer CABECALHOSECRETO")
	req.RemoteAddr = "9.9.9.9:1234"
	h.ServeHTTP(httptest.NewRecorder(), req)
	out := buf.String()
	for _, want := range []string{"status=418", "path=/x", "method=POST"} {
		if !strings.Contains(out, want) {
			t.Errorf("log %q deveria conter %q", out, want)
		}
	}
	for _, bad := range []string{"QUERYSECRETA", "CABECALHOSECRETO", "corpo-secreto", "9.9.9.9"} {
		if strings.Contains(out, bad) {
			t.Errorf("log vazou %q: %s", bad, out)
		}
	}
}

func TestLogging_resposta500VaiParaOLogComoErro(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	h := Logging(log, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusInternalServerError) }))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/admin/sessions?x=SEGREDO", nil))
	out := buf.String()
	if !strings.Contains(out, "level=ERROR") || !strings.Contains(out, `msg="resposta 500"`) {
		t.Errorf("um 500 deveria gerar um registro de erro, log: %s", out)
	}
	if strings.Contains(out, "SEGREDO") {
		t.Errorf("log vazou a query: %s", out)
	}
}

func TestLogging_respostasAbaixoDe500NaoViramErro(t *testing.T) {
	for _, code := range []int{http.StatusOK, http.StatusUnauthorized, http.StatusTooManyRequests} {
		var buf bytes.Buffer
		log := slog.New(slog.NewTextHandler(&buf, nil))
		h := Logging(log, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(code) }))
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/x", nil))
		if strings.Contains(buf.String(), "level=ERROR") {
			t.Errorf("status %d não deveria ser erro: %s", code, buf.String())
		}
	}
}

func TestRateLimitBehindProxy(t *testing.T) {
	h := RateLimitBehindProxy(2, ok)
	call := func(xff string) int {
		req := httptest.NewRequest(http.MethodPost, "/api/token", nil)
		req.RemoteAddr = "10.0.0.1:5000" // sempre o proxy
		req.Header.Set("X-Forwarded-For", xff)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	for i := 0; i < 2; i++ {
		if c := call("9.9.9.9"); c != http.StatusOK {
			t.Fatalf("requisição %d: status %d", i+1, c)
		}
	}
	if c := call("9.9.9.9"); c != http.StatusTooManyRequests {
		t.Errorf("3ª do mesmo IP real: status %d, want 429", c)
	}
	if c := call("8.8.8.8"); c != http.StatusOK {
		t.Errorf("outro IP real: status %d, want 200", c)
	}
	// valor forjado pelo cliente vem antes; só o último (do proxy) conta
	if c := call("1.1.1.1, 9.9.9.9"); c != http.StatusTooManyRequests {
		t.Errorf("IP forjado à frente da lista: status %d, want 429", c)
	}
}
