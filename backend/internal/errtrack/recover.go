package errtrack

import (
	"fmt"

	"github.com/getsentry/sentry-go"
)

// RecoverAndRepanic se usa como `defer errtrack.RecoverAndRepanic()` no topo de
// uma goroutine. Se ela entrar em panic, o panic é enviado ao Sentry (quando
// ligado), o envio é esperado por até 2 s e o MESMO valor é relançado: o
// processo cai como cairia sem o Sentry, só que com o aviso enviado.
func RecoverAndRepanic() {
	v := recover() // precisa ser chamado direto pela função adiada
	if v == nil {
		return
	}
	reportPanic(v)
	panic(v)
}

func reportPanic(v any) {
	defer func() { _ = recover() }() // o Sentry nunca atrapalha o panic original
	if !Enabled() {
		return
	}
	ev := sentry.NewEvent()
	ev.Level = sentry.LevelFatal
	ev.Message = "panic em segundo plano: " + fmt.Sprint(v)
	ev.Fingerprint = []string{"panic em segundo plano"}
	ev.Exception = []sentry.Exception{{
		Type: "panic", Value: fmt.Sprint(v), Stacktrace: sentry.NewStacktrace(),
	}}
	sentry.CaptureEvent(ev)
	sentry.Flush(flushTimeout)
}
