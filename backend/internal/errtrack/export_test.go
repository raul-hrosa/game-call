package errtrack

import (
	"log/slog"
	"time"
)

// NewHandlerWithClock cria o handler com um relógio falso, para testar o limite por minuto.
func NewHandlerWithClock(next slog.Handler, now func() time.Time) slog.Handler {
	return newHandler(next, now)
}
