package admin

import (
	"net/http"
	"testing"

	"github.com/prometheus/client_golang/prometheus"

	"videocall/internal/metrics"
	"videocall/internal/metrics/metricstest"
)

func TestLogin_contaSucessoEFalha(t *testing.T) {
	reg := prometheus.NewRegistry()
	h := NewLoginHandler(testCfg(), metrics.New(reg))
	do(h, http.MethodPost, "/x", "", `{"password":"senha-admin"}`) // certo
	do(h, http.MethodPost, "/x", "", `{"password":"errada"}`)      // senha errada
	do(h, http.MethodPost, "/x", "", `{nope`)                      // corpo quebrado
	do(h, http.MethodGet, "/x", "", ``)                            // método: não é tentativa de login

	if got := metricstest.Value(t, reg, "videocall_admin_logins_total", "result", "success"); got != 1 {
		t.Errorf("success = %v, quero 1", got)
	}
	if got := metricstest.Value(t, reg, "videocall_admin_logins_total", "result", "failure"); got != 2 {
		t.Errorf("failure = %v, quero 2", got)
	}
}

func TestLogin_metricsNuloFunciona(t *testing.T) {
	h := NewLoginHandler(testCfg(), nil)
	if rec := do(h, http.MethodPost, "/x", "", `{"password":"senha-admin"}`); rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
}
