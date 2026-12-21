// Package errtracktest dá aos testes um transporte falso do Sentry.
package errtracktest

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/getsentry/sentry-go"

	"videocall/internal/errtrack"
)

// Recorder guarda os eventos que o SDK mandaria ao Sentry.
type Recorder struct {
	mu     sync.Mutex
	events []*sentry.Event
}

func (r *Recorder) Configure(sentry.ClientOptions) {}
func (r *Recorder) SendEvent(e *sentry.Event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, e)
}
func (r *Recorder) Flush(time.Duration) bool              { return true }
func (r *Recorder) FlushWithContext(context.Context) bool { return true }
func (r *Recorder) Close()                                {}

// Events devolve uma cópia dos eventos recebidos até agora.
func (r *Recorder) Events() []*sentry.Event {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]*sentry.Event(nil), r.events...)
}

// Enable liga o SDK com o Recorder como transporte e o desliga ao fim do teste.
// Os testes que o usam não rodam em paralelo (o SDK é global).
func Enable(t testing.TB) *Recorder {
	t.Helper()
	rec := &Recorder{}
	_, on, err := errtrack.Init(errtrack.Options{
		DSN: "https://public@example.invalid/1", Transport: rec,
	})
	if err != nil || !on {
		t.Fatalf("errtracktest.Enable: on=%v err=%v", on, err)
	}
	t.Cleanup(errtrack.Disable)
	return rec
}
