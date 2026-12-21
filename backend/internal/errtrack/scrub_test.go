package errtrack

import (
	"reflect"
	"testing"

	"github.com/getsentry/sentry-go"
)

func TestScrubEvent_removeDadosSensiveis(t *testing.T) {
	e := &sentry.Event{
		Request: &sentry.Request{
			URL: "https://x/y", Data: `{"password":"s"}`, QueryString: "senha=1", Cookies: "a=b",
			Headers: map[string]string{"Authorization": "Bearer s", "cookie": "a=b", "Set-Cookie": "c=d", "X-Outro": "ok"},
		},
		User: sentry.User{ID: "1", Email: "a@b.c", IPAddress: "1.2.3.4"},
	}
	got := scrubEvent(e)
	if got.Request.Data != "" || got.Request.QueryString != "" || got.Request.Cookies != "" {
		t.Errorf("campos sobraram: %+v", got.Request)
	}
	if len(got.Request.Headers) != 1 || got.Request.Headers["X-Outro"] != "ok" {
		t.Errorf("cabeçalhos: %v", got.Request.Headers)
	}
	if !reflect.DeepEqual(got.User, sentry.User{}) {
		t.Errorf("usuário: %+v", got.User)
	}
}

func TestScrubEvent_semRequestNaoQuebra(t *testing.T) {
	if got := scrubEvent(&sentry.Event{Message: "m"}); got == nil || got.Message != "m" {
		t.Fatalf("got %+v", got)
	}
	if scrubEvent(nil) != nil {
		t.Fatal("nil deveria continuar nil")
	}
}

func TestDefaultRelease_naoPanica(t *testing.T) {
	_ = defaultRelease() // pode ser vazio fora de um build com git
}
