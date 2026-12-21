package errtrack_test

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/getsentry/sentry-go"

	"videocall/internal/errtrack"
	"videocall/internal/errtrack/errtracktest"
)

func TestInit_semDSNFicaDesligado(t *testing.T) {
	flush, on, err := errtrack.Init(errtrack.Options{})
	if err != nil || on || errtrack.Enabled() {
		t.Fatalf("on=%v enabled=%v err=%v", on, errtrack.Enabled(), err)
	}
	flush() // não pode dar panic
}

func TestInit_DSNInvalidoDevolveErroEFicaDesligado(t *testing.T) {
	flush, on, err := errtrack.Init(errtrack.Options{DSN: "isto-nao-e-dsn"})
	if err == nil || on || errtrack.Enabled() {
		t.Fatalf("on=%v enabled=%v err=%v", on, errtrack.Enabled(), err)
	}
	flush()
}

func TestInit_ligadoComTransporteFalso(t *testing.T) {
	rec := errtracktest.Enable(t)
	if !errtrack.Enabled() {
		t.Fatal("deveria estar ligado")
	}
	sentry.CaptureMessage("x")
	sentry.Flush(0)
	evs := rec.Events()
	if len(evs) != 1 {
		t.Fatalf("eventos = %d, quero 1", len(evs))
	}
	if evs[0].ServerName != "backend" || evs[0].Environment != "development" {
		t.Fatalf("server_name=%q environment=%q", evs[0].ServerName, evs[0].Environment)
	}
}

func TestInit_ambienteSobrescreve(t *testing.T) {
	rec := &errtracktest.Recorder{}
	_, on, err := errtrack.Init(errtrack.Options{DSN: "https://public@example.invalid/1", Environment: "production", Transport: rec})
	if err != nil || !on {
		t.Fatalf("on=%v err=%v", on, err)
	}
	t.Cleanup(errtrack.Disable)
	sentry.CaptureMessage("x")
	if evs := rec.Events(); len(evs) != 1 || evs[0].Environment != "production" {
		t.Fatalf("eventos: %+v", evs)
	}
}

func TestEnable_desligaNoCleanup(t *testing.T) {
	t.Run("liga", func(t *testing.T) {
		errtracktest.Enable(t)
		if !errtrack.Enabled() {
			t.Fatal("deveria estar ligado dentro do subteste")
		}
	})
	if errtrack.Enabled() {
		t.Fatal("o cleanup deveria ter desligado o SDK")
	}
}

func TestScrub_removeDadosSensiveisDoEventoEnviado(t *testing.T) {
	rec := errtracktest.Enable(t)
	sentry.WithScope(func(scope *sentry.Scope) {
		scope.SetUser(sentry.User{ID: "u1", Email: "a@b.c", IPAddress: "1.2.3.4"})
		scope.SetRequest(mustRequest())
		sentry.CaptureMessage("com dados")
	})
	evs := rec.Events()
	if len(evs) != 1 {
		t.Fatalf("eventos = %d", len(evs))
	}
	e := evs[0]
	if !reflect.DeepEqual(e.User, sentry.User{}) {
		t.Errorf("usuário não foi removido: %+v", e.User)
	}
	if e.Request == nil {
		t.Fatal("esperava a requisição no evento")
	}
	if e.Request.Data != "" || e.Request.QueryString != "" || e.Request.Cookies != "" {
		t.Errorf("corpo/query/cookies sobraram: %+v", e.Request)
	}
	for k := range e.Request.Headers {
		switch k {
		case "Authorization", "Cookie", "Set-Cookie":
			t.Errorf("cabeçalho sensível sobrou: %s", k)
		}
	}
}

// Uma rota como /api/admin/sessions/42/events carrega o id de uma sessão; ele não
// pode seguir no evento (o painel do Sentry é de terceiros).
func TestScrub_idsNumericosDoCaminhoSaemDaURL(t *testing.T) {
	rec := errtracktest.Enable(t)
	sentry.WithScope(func(scope *sentry.Scope) {
		scope.SetRequest(httptest.NewRequest(http.MethodGet, "/api/admin/sessions/42/events?before=7", nil))
		sentry.CaptureMessage("com id na rota")
	})
	evs := rec.Events()
	if len(evs) != 1 || evs[0].Request == nil {
		t.Fatalf("eventos: %+v", evs)
	}
	u := evs[0].Request.URL
	if strings.Contains(u, "42") || strings.Contains(u, "before") {
		t.Errorf("a URL ainda leva dados da requisição: %q", u)
	}
	if !strings.HasSuffix(u, "/api/admin/sessions/{id}/events") {
		t.Errorf("URL = %q, queria terminar em /api/admin/sessions/{id}/events", u)
	}
}

// O erro de Init vai para o log; um DSN malformado pode ter a chave dentro.
func TestInit_erroDeDSNNaoRevelaAChave(t *testing.T) {
	t.Cleanup(errtrack.Disable)
	_, on, err := errtrack.Init(errtrack.Options{DSN: "https://chavesecreta123@exemplo.invalid"}) // sem o id do projeto
	if err == nil || on {
		t.Fatalf("on=%v err=%v", on, err)
	}
	if strings.Contains(err.Error(), "chavesecreta123") {
		t.Errorf("o erro revela a chave do DSN: %v", err)
	}
}

func mustRequest() *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/x?senha=1", strings.NewReader(`{"password":"s"}`))
	r.Header.Set("Authorization", "Bearer s")
	r.Header.Set("Cookie", "a=b")
	r.Header.Set("X-Outro", "ok")
	return r
}
