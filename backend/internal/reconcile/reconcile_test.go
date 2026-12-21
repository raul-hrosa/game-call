package reconcile

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"videocall/internal/metrics"
	"videocall/internal/metrics/metricstest"
	"videocall/internal/store"
)

var t0 = time.UnixMilli(1_700_000_000_000)

type fakeRoster struct {
	ids   []string
	err   error
	block bool // espera o ctx cancelar, como uma chamada de rede lenta
	calls atomic.Int32
}

func (f *fakeRoster) Identities(ctx context.Context) ([]string, error) {
	f.calls.Add(1)
	if f.block {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return f.ids, f.err
}

type rig struct {
	t   *testing.T
	st  *store.Store
	reg *prometheus.Registry
	log *bytes.Buffer
	rec *Reconciler
	ros *fakeRoster
}

// newRig monta um Reconciler com o relógio em now.
func newRig(t *testing.T, now time.Time, ids ...string) *rig {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	reg := prometheus.NewRegistry()
	buf := &bytes.Buffer{}
	ros := &fakeRoster{ids: ids}
	return &rig{t: t, st: st, reg: reg, log: buf, ros: ros, rec: &Reconciler{
		Store: st, Roster: ros, Every: time.Hour, Now: func() time.Time { return now },
		Log: slog.New(slog.NewTextHandler(buf, nil)), Metrics: metrics.New(reg),
	}}
}

func (r *rig) join(identity string, at time.Time) int64 {
	r.t.Helper()
	ctx := context.Background()
	var id int64
	err := r.st.InTx(ctx, func(tx *store.Tx) error {
		var err error
		id, err = tx.UpsertJoin(ctx, store.Join{SID: "PA_" + identity, Identity: identity, Name: identity, JoinedAt: at})
		return err
	})
	if err != nil {
		r.t.Fatal(err)
	}
	return id
}

func (r *rig) event(sessionID int64, at time.Time) {
	r.t.Helper()
	ctx := context.Background()
	err := r.st.InTx(ctx, func(tx *store.Tx) error {
		return tx.InsertSessionEvent(ctx, store.SessionEvent{SessionID: &sessionID, Type: "connection_quality", OccurredAt: at, Detail: []byte(`{}`)})
	})
	if err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) session(id int64) store.Session {
	r.t.Helper()
	list, err := r.st.ListSessions(context.Background(), 0, 100)
	if err != nil {
		r.t.Fatal(err)
	}
	for _, s := range list {
		if s.ID == id {
			return s
		}
	}
	r.t.Fatalf("sessão %d não encontrada", id)
	return store.Session{}
}

func (r *rig) metric(name string, labels ...string) float64 {
	return metricstest.Value(r.t, r.reg, name, labels...)
}

func TestOnce_fechaAusenteComUltimoEvento(t *testing.T) {
	now := t0.Add(30 * time.Minute)
	r := newRig(t, now, "presente-1")
	present := r.join("presente-1", t0.Add(5*time.Minute))
	gone := r.join("ausente-2", t0.Add(5*time.Minute))
	r.event(gone, t0.Add(8*time.Minute))
	r.event(gone, t0.Add(12*time.Minute))
	recent := r.join("recente-3", now.Add(-time.Minute)) // dentro da carência

	if err := r.rec.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s := r.session(gone); s.EndReason != "reconciled" || s.LeftAt == nil || !s.LeftAt.Equal(t0.Add(12*time.Minute)) {
		t.Errorf("ausente deveria fechar no último evento: %+v", s)
	}
	if s := r.session(present); s.LeftAt != nil {
		t.Errorf("quem está na sala não pode fechar: %+v", s)
	}
	if s := r.session(recent); s.LeftAt != nil {
		t.Errorf("sessão dentro da carência não pode fechar: %+v", s)
	}
	if got := r.metric("videocall_reconcile_runs_total", "result", "ok"); got != 1 {
		t.Errorf("runs ok = %v", got)
	}
	if got := r.metric("videocall_reconcile_sessions_closed_total"); got != 1 {
		t.Errorf("closed = %v", got)
	}
}

func TestOnce_semEventosUsaAEntrada(t *testing.T) {
	r := newRig(t, t0.Add(time.Hour))
	id := r.join("a-1", t0.Add(10*time.Minute))
	if err := r.rec.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s := r.session(id); s.EndReason != "reconciled" || !s.LeftAt.Equal(t0.Add(10*time.Minute)) {
		t.Fatalf("sem eventos deveria sair na hora da entrada: %+v", s)
	}
}

func TestOnce_respeitaACarencia(t *testing.T) {
	now := t0.Add(time.Hour)
	r := newRig(t, now)
	just := r.join("a-1", now.Add(-DefaultGrace+time.Second)) // entrou há menos que a carência
	old := r.join("b-2", now.Add(-DefaultGrace-time.Second))  // entrou há mais
	if err := r.rec.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s := r.session(just); s.LeftAt != nil {
		t.Errorf("dentro da carência: %+v", s)
	}
	if s := r.session(old); s.LeftAt == nil {
		t.Errorf("fora da carência deveria fechar: %+v", s)
	}
}

func TestOnce_erroDoRosterNaoFechaNada(t *testing.T) {
	r := newRig(t, t0.Add(time.Hour))
	id := r.join("a-1", t0)
	r.ros.err = errors.New("livekit fora do ar")
	if err := r.rec.Once(context.Background()); err == nil {
		t.Fatal("deveria devolver o erro")
	}
	if s := r.session(id); s.LeftAt != nil {
		t.Fatalf("com o LiveKit em erro nada pode fechar: %+v", s)
	}
	if got := r.metric("videocall_reconcile_runs_total", "result", "error"); got != 1 {
		t.Errorf("runs error = %v", got)
	}
	if got := r.metric("videocall_reconcile_last_success_timestamp_seconds"); got != 0 {
		t.Errorf("last_success não deveria avançar: %v", got)
	}
	if !strings.Contains(r.log.String(), "level=WARN") {
		t.Errorf("a falha do LiveKit deveria ser um aviso: %s", r.log.String())
	}
}

func TestOnce_naoSobrescreveSaidaReal(t *testing.T) {
	r := newRig(t, t0.Add(time.Hour))
	id := r.join("a-1", t0)
	ctx := context.Background()
	if err := r.st.InTx(ctx, func(tx *store.Tx) error { return tx.CloseSession(ctx, "PA_a-1", t0.Add(time.Minute), "left") }); err != nil {
		t.Fatal(err)
	}
	if err := r.rec.Once(ctx); err != nil {
		t.Fatal(err)
	}
	if s := r.session(id); s.EndReason != "left" || !s.LeftAt.Equal(t0.Add(time.Minute)) {
		t.Fatalf("a saída real foi sobrescrita: %+v", s)
	}
}

func TestOnce_saidaRealQueChegaDepoisVence(t *testing.T) {
	// o backend reiniciou, a reconciliação fechou a sessão, e só então o LiveKit
	// reenviou o participant_left verdadeiro
	r := newRig(t, t0.Add(time.Hour))
	id := r.join("a-1", t0)
	ctx := context.Background()
	if err := r.rec.Once(ctx); err != nil {
		t.Fatal(err)
	}
	if s := r.session(id); s.EndReason != "reconciled" {
		t.Fatalf("pré-condição: %+v", s)
	}
	if err := r.st.InTx(ctx, func(tx *store.Tx) error { return tx.CloseSession(ctx, "PA_a-1", t0.Add(20*time.Minute), "left") }); err != nil {
		t.Fatal(err)
	}
	if s := r.session(id); s.EndReason != "left" || !s.LeftAt.Equal(t0.Add(20*time.Minute)) {
		t.Fatalf("a saída real deveria vencer a estimativa: %+v", s)
	}
}

func TestOnce_duasVezesFechaUmaSo(t *testing.T) {
	r := newRig(t, t0.Add(time.Hour))
	r.join("a-1", t0)
	for i := 0; i < 2; i++ {
		if err := r.rec.Once(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if got := r.metric("videocall_reconcile_sessions_closed_total"); got != 1 {
		t.Errorf("closed = %v, quero 1", got)
	}
	if got := r.metric("videocall_reconcile_runs_total", "result", "ok"); got != 2 {
		t.Errorf("runs ok = %v, quero 2", got)
	}
}

func TestOnce_logNaoTemIdentidadeNemNome(t *testing.T) {
	r := newRig(t, t0.Add(time.Hour))
	r.join("fulano-1234", t0)
	if err := r.rec.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	out := r.log.String()
	if !strings.Contains(out, "count=1") {
		t.Errorf("deveria registrar quantas fechou: %s", out)
	}
	if strings.Contains(out, "fulano") {
		t.Errorf("o log vazou a identidade: %s", out)
	}
}

func TestRun_rodaLogoERepeteEParaNoCancel(t *testing.T) {
	r := newRig(t, t0.Add(time.Hour))
	r.rec.Every = 20 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { r.rec.Run(ctx); close(done) }()
	waitFor(t, "três passadas", func() bool { return r.ros.calls.Load() >= 3 })
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run não parou ao cancelar o contexto")
	}
}

func TestRun_paraMesmoComRosterBloqueado(t *testing.T) {
	r := newRig(t, t0.Add(time.Hour))
	r.ros.block = true
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { r.rec.Run(ctx); close(done) }()
	waitFor(t, "a primeira chamada ao Roster", func() bool { return r.ros.calls.Load() >= 1 })
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run ficou preso numa chamada lenta ao LiveKit")
	}
	if strings.Contains(r.log.String(), "level=WARN") || strings.Contains(r.log.String(), "level=ERROR") {
		t.Errorf("cancelar no encerramento não é erro para registrar: %s", r.log.String())
	}
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("tempo esgotado esperando: %s", what)
}
