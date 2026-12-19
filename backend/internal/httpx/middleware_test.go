package httpx

import (
	"net/http"
	"net/http/httptest"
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
	if got := rec.Header().Get("Access-Control-Allow-Methods"); got != "POST, OPTIONS" {
		t.Errorf("Allow-Methods = %q", got)
	}
	if got := rec.Header().Get("Access-Control-Allow-Headers"); got != "Content-Type" {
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
