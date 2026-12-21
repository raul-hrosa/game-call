package worker

import (
	"context"
	"log/slog"
	"testing"
	"time"
)

func (e *env) reaper(now time.Time) *Reaper {
	return &Reaper{
		Store: e.st, StaleAfter: 12 * time.Hour, Retention: 90 * 24 * time.Hour,
		Every: time.Hour, Now: func() time.Time { return now }, Log: slog.Default(),
	}
}

func (e *env) joinAt(identity, sid string, at time.Time) {
	e.apply(e.raw("livekit", "participant_joined", identity, sid, at, joinedPayload(identity, at)))
}

func (e *env) leaveAt(identity, sid string, joined, at time.Time) {
	e.apply(e.raw("livekit", "participant_left", identity, sid, at, joinedPayload(identity, joined)))
}

func TestReaper_fechaSessaoPresa(t *testing.T) {
	e := newEnv(t)
	e.joinAt("a-1", "PA_1", t0)
	now := t0.Add(13 * time.Hour)
	if err := e.reaper(now).Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	s := e.sessions()[0]
	if s.EndReason != "timeout" || s.LeftAt == nil || !s.LeftAt.Equal(now) {
		t.Fatalf("sessão: %+v", s)
	}
}

func TestReaper_naoMexeEmSessaoRecente(t *testing.T) {
	e := newEnv(t)
	e.joinAt("a-1", "PA_1", t0)
	if err := e.reaper(t0.Add(2 * time.Hour)).Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s := e.sessions()[0]; s.LeftAt != nil {
		t.Fatalf("sessão recente foi fechada: %+v", s)
	}
}

func TestReaper_retencao(t *testing.T) {
	e := newEnv(t)
	day := 24 * time.Hour
	e.joinAt("velha-1", "PA_1", t0)
	e.leaveAt("velha-1", "PA_1", t0, t0.Add(time.Hour))
	e.joinAt("nova-1", "PA_2", t0.Add(95*day))
	e.leaveAt("nova-1", "PA_2", t0.Add(95*day), t0.Add(95*day+time.Hour))

	if err := e.reaper(t0.Add(100 * day)).Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	ss := e.sessions()
	if len(ss) != 1 || ss[0].Identity != "nova-1" {
		t.Fatalf("sessões restantes: %+v", ss)
	}
}

func TestReaper_RunParaQuandoOContextoAcaba(t *testing.T) {
	e := newEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.reaper(t0).Run(ctx); close(done) }()
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run não parou depois do cancelamento")
	}
}
