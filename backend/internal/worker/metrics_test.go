package worker

import (
	"context"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"videocall/internal/metrics"
	"videocall/internal/metrics/metricstest"
)

func (e *env) withMetrics() *prometheus.Registry {
	reg := prometheus.NewRegistry()
	e.p.Metrics = metrics.New(reg)
	return reg
}

func applied(t *testing.T, reg *prometheus.Registry, typ, result string) float64 {
	t.Helper()
	return metricstest.Value(t, reg, "videocall_events_applied_total", "type", typ, "result", result)
}

func TestApply_contaAplicado(t *testing.T) {
	e := newEnv(t)
	reg := e.withMetrics()
	e.apply(e.raw("livekit", "participant_joined", "Rafa-1", "PA_1", t0, joinedPayload("Rafa", t0)))
	e.apply(e.raw("browser", "reconnected", "Rafa-1", "", t0.Add(time.Second), `{}`))
	if got := applied(t, reg, "participant_joined", "applied"); got != 1 {
		t.Errorf("joined/applied = %v, quero 1", got)
	}
	if got := applied(t, reg, "reconnected", "applied"); got != 1 {
		t.Errorf("reconnected/applied = %v, quero 1", got)
	}
	if got := metricstest.Value(t, reg, "videocall_event_apply_duration_seconds"); got != 2 {
		t.Errorf("observações da duração = %v, quero 2", got)
	}
}

func TestApply_contaEsperaEOrfao(t *testing.T) {
	e := newEnv(t) // MaxAttempts = 2
	reg := e.withMetrics()
	br := e.raw("browser", "media_error", "Fantasma-1", "", t0, `{"kind":"camera"}`)
	e.apply(br)
	e.apply(br)
	e.apply(br)
	if got := applied(t, reg, "media_error", "waiting"); got != 2 {
		t.Errorf("waiting = %v, quero 2", got)
	}
	if got := applied(t, reg, "media_error", "orphaned"); got != 1 {
		t.Errorf("orphaned = %v, quero 1", got)
	}
	if got := applied(t, reg, "media_error", "applied"); got != 0 {
		t.Errorf("applied = %v, quero 0", got)
	}
}

func TestApply_contaIgnorado(t *testing.T) {
	e := newEnv(t)
	reg := e.withMetrics()
	e.apply(e.raw("livekit", "track_published", "a-1", "PA_1", t0, `{}`))
	e.apply(e.raw("livekit", "participant_joined", "a-1", "", t0, joinedPayload("a", t0)))
	e.apply(e.raw("livekit", "participant_left", "a-1", "", t0, joinedPayload("a", t0)))
	if got := applied(t, reg, "other", "ignored"); got != 1 {
		t.Errorf("tipo desconhecido = %v, quero 1", got)
	}
	if got := applied(t, reg, "participant_joined", "ignored"); got != 1 {
		t.Errorf("joined sem sid = %v, quero 1", got)
	}
	if got := applied(t, reg, "participant_left", "ignored"); got != 1 {
		t.Errorf("left sem sid = %v, quero 1", got)
	}
}

func TestApply_jaProcessadoNaoConta(t *testing.T) {
	e := newEnv(t)
	reg := e.withMetrics()
	id := e.raw("livekit", "participant_joined", "Rafa-1", "PA_1", t0, joinedPayload("Rafa", t0))
	e.apply(id)
	e.apply(id) // segunda vez: já processado
	if got := applied(t, reg, "participant_joined", "applied"); got != 1 {
		t.Errorf("applied = %v, quero 1", got)
	}
}

func TestApply_contaErroEDevolveOErro(t *testing.T) {
	e := newEnv(t)
	reg := e.withMetrics()
	id := e.raw("livekit", "participant_joined", "Rafa-1", "PA_1", t0, joinedPayload("Rafa", t0))
	ev, err := e.st.GetRaw(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	e.st.Close()
	if err := e.p.Apply(context.Background(), ev); err == nil {
		t.Fatal("Apply com o banco fechado deveria devolver erro")
	}
	if got := applied(t, reg, "participant_joined", "error"); got != 1 {
		t.Errorf("error = %v, quero 1", got)
	}
}

func TestApply_metricsNulo(t *testing.T) {
	e := newEnv(t) // Processor.Metrics nulo
	ev := e.apply(e.raw("livekit", "participant_joined", "Rafa-1", "PA_1", t0, joinedPayload("Rafa", t0)))
	if ev.ProcessedAt == nil {
		t.Fatal("deveria ter processado")
	}
}

func TestReaper_contaTimeoutERetencao(t *testing.T) {
	e := newEnv(t)
	// a-1 entrou há 1 dia e meio: o timeout a fecha na entrada (recente, a retenção a poupa)
	e.joinAt("a-1", "PA_1", t0.Add(98*24*time.Hour))
	e.joinAt("b-1", "PA_2", t0)
	e.leaveAt("b-1", "PA_2", t0, t0.Add(time.Hour)) // fechada e antiga: a retenção apaga
	reg := prometheus.NewRegistry()
	r := e.reaper(t0.Add(100 * 24 * time.Hour))
	r.Metrics = metrics.New(reg)
	if err := r.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := metricstest.Value(t, reg, "videocall_sessions_timed_out_total"); got != 1 {
		t.Errorf("timed_out = %v, quero 1", got)
	}
	if got := metricstest.Value(t, reg, "videocall_purged_sessions_total"); got != 1 {
		t.Errorf("purged = %v, quero 1 (só a b-1; a a-1 acabou de fechar por timeout e não é antiga)", got)
	}
}

func TestReaper_metricsNulo(t *testing.T) {
	e := newEnv(t)
	e.joinAt("a-1", "PA_1", t0)
	if err := e.reaper(t0.Add(13 * time.Hour)).Once(context.Background()); err != nil {
		t.Fatal(err)
	}
}
