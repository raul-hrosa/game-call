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
			Headers: map[string]string{"Authorization": "Bearer s", "cookie": "a=b", "Set-Cookie": "c=d", "Content-Type": "application/json"},
		},
		User: sentry.User{ID: "1", Email: "a@b.c", IPAddress: "1.2.3.4"},
	}
	got := scrubEvent(e)
	if got.Request.Data != "" || got.Request.QueryString != "" || got.Request.Cookies != "" {
		t.Errorf("campos sobraram: %+v", got.Request)
	}
	if len(got.Request.Headers) != 1 || got.Request.Headers["Content-Type"] != "application/json" {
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

func TestScrubEvent_cabecalhosSoPorListaPermitida(t *testing.T) {
	e := &sentry.Event{Request: &sentry.Request{Headers: map[string]string{
		"X-Forwarded-For": "9.9.9.9", "cf-connecting-ip": "9.9.9.9", "X-Real-Ip": "9.9.9.9",
		"Forwarded": "for=9.9.9.9", "Via": "1.1 proxy", "X-Qualquer": "x",
		"Content-Type": "application/json", "Host": "api.exemplo",
	}}}
	got := scrubEvent(e).Request.Headers
	if len(got) != 2 || got["Content-Type"] == "" || got["Host"] == "" {
		t.Errorf("só Content-Type e Host deveriam sobrar, sobrou %v", got)
	}
}
