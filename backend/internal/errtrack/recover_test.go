package errtrack_test

import (
	"encoding/json"
	"strings"
	"testing"

	"videocall/internal/errtrack"
	"videocall/internal/errtrack/errtracktest"
)

// recovered roda f e devolve o valor do panic que subiu (nil se não subiu).
func recovered(f func()) (got any) {
	defer func() { got = recover() }()
	f()
	return nil
}

func TestRecoverAndRepanic_capturaERelanca(t *testing.T) {
	rec := errtracktest.Enable(t)
	got := recovered(func() {
		defer errtrack.RecoverAndRepanic()
		panic("falhou")
	})
	if got != "falhou" {
		t.Fatalf("o mesmo valor deveria ser relançado, mas recuperei %v", got)
	}
	evs := rec.Events()
	if len(evs) != 1 {
		t.Fatalf("eventos = %d, quero 1", len(evs))
	}
	raw, _ := json.Marshal(evs[0])
	if !strings.Contains(string(raw), "falhou") || !strings.Contains(string(raw), "panic em segundo plano") {
		t.Errorf("o evento não descreve o panic: %s", raw)
	}
}

func TestRecoverAndRepanic_semPanicNaoFazNada(t *testing.T) {
	rec := errtracktest.Enable(t)
	if got := recovered(func() { defer errtrack.RecoverAndRepanic() }); got != nil {
		t.Fatalf("sem panic nada deveria subir, mas subiu %v", got)
	}
	if n := len(rec.Events()); n != 0 {
		t.Fatalf("eventos = %d, quero 0", n)
	}
}

func TestRecoverAndRepanic_semSentryTambemRelanca(t *testing.T) {
	got := recovered(func() {
		defer errtrack.RecoverAndRepanic()
		panic("sem sentry")
	})
	if got != "sem sentry" {
		t.Fatalf("recuperei %v", got)
	}
}

func TestRecoverAndRepanic_panicsDiferentesNaoCompartilhamFingerprint(t *testing.T) {
	rec := errtracktest.Enable(t)
	for _, v := range []string{"primeiro", "segundo"} {
		recovered(func() {
			defer errtrack.RecoverAndRepanic()
			panic(v)
		})
	}
	evs := rec.Events()
	if len(evs) != 2 {
		t.Fatalf("eventos = %d, quero 2", len(evs))
	}
	for _, e := range evs {
		if len(e.Fingerprint) != 0 {
			t.Errorf("um fingerprint fixo juntaria panics diferentes num problema só: %v", e.Fingerprint)
		}
	}
}
