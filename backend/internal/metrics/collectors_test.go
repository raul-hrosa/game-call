package metrics_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"videocall/internal/metrics"
	"videocall/internal/metrics/metricstest"
)

func TestRegisterDB_emiteTresMedidores(t *testing.T) {
	reg := prometheus.NewRegistry()
	m := metrics.New(reg)
	m.RegisterDB(func(context.Context) (metrics.DBStats, error) {
		return metrics.DBStats{Pending: 3, OldestPendingAge: 90 * time.Second, OpenSessions: 2}, nil
	})
	if got := metricstest.Value(t, reg, "videocall_outbox_pending"); got != 3 {
		t.Errorf("outbox_pending = %v, quero 3", got)
	}
	if got := metricstest.Value(t, reg, "videocall_outbox_oldest_pending_age_seconds"); got != 90 {
		t.Errorf("idade = %v, quero 90", got)
	}
	if got := metricstest.Value(t, reg, "videocall_sessions_open"); got != 2 {
		t.Errorf("sessions_open = %v, quero 2", got)
	}
}

func TestRegisterDB_umaConsultaPorColeta(t *testing.T) {
	reg := prometheus.NewRegistry()
	m := metrics.New(reg)
	calls := 0
	m.RegisterDB(func(context.Context) (metrics.DBStats, error) { calls++; return metrics.DBStats{}, nil })
	if _, err := reg.Gather(); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("consultas por coleta = %d, quero 1", calls)
	}
}

func TestRegisterDB_falhaOmiteAmostrasEContaErro(t *testing.T) {
	reg := prometheus.NewRegistry()
	m := metrics.New(reg)
	m.RegisterDB(func(context.Context) (metrics.DBStats, error) {
		return metrics.DBStats{}, errors.New("banco fora")
	})
	// Lido primeiro: cada Gather é uma coleta e conta um erro.
	if got := metricstest.Value(t, reg, "videocall_db_stats_errors_total"); got != 1 {
		t.Errorf("db_stats_errors_total = %v, quero 1", got)
	}
	for _, name := range []string{"videocall_outbox_pending", "videocall_outbox_oldest_pending_age_seconds", "videocall_sessions_open"} {
		if n := metricstest.SeriesCount(t, reg, name); n != 0 {
			t.Errorf("%s tem %d séries, quero 0 quando o banco falha", name, n)
		}
	}
}

func TestRegisterDB_naoPendura(t *testing.T) {
	restore := metrics.SetDBTimeoutForTest(50 * time.Millisecond)
	defer restore()
	reg := prometheus.NewRegistry()
	m := metrics.New(reg)
	m.RegisterDB(func(ctx context.Context) (metrics.DBStats, error) {
		<-ctx.Done()
		return metrics.DBStats{}, ctx.Err()
	})
	done := make(chan struct{})
	go func() { reg.Gather(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("a coleta ficou presa além do timeout")
	}
	// Esta leitura é outra coleta, então o contador já passa de 1.
	if got := metricstest.Value(t, reg, "videocall_db_stats_errors_total"); got < 1 {
		t.Errorf("db_stats_errors_total = %v, quero >= 1", got)
	}
}

func TestRegisterDB_nuloEDiscardNaoFazemNada(t *testing.T) {
	var m *metrics.Metrics
	m.RegisterDB(func(context.Context) (metrics.DBStats, error) { return metrics.DBStats{}, nil })
	metrics.Discard().RegisterDB(func(context.Context) (metrics.DBStats, error) { return metrics.DBStats{}, nil })
}

type filaFalsa struct {
	len  int
	full uint64
}

func (f *filaFalsa) Len() int          { return f.len }
func (f *filaFalsa) FullCount() uint64 { return f.full }

func TestRegisterQueue_leDaFila(t *testing.T) {
	reg := prometheus.NewRegistry()
	m := metrics.New(reg)
	q := &filaFalsa{len: 7, full: 3}
	m.RegisterQueue(q)
	if got := metricstest.Value(t, reg, "videocall_queue_depth"); got != 7 {
		t.Errorf("queue_depth = %v, quero 7", got)
	}
	if got := metricstest.Value(t, reg, "videocall_queue_full_total"); got != 3 {
		t.Errorf("queue_full_total = %v, quero 3", got)
	}
	q.len, q.full = 1, 5
	if got := metricstest.Value(t, reg, "videocall_queue_depth"); got != 1 {
		t.Errorf("queue_depth depois = %v, quero 1", got)
	}
	if got := metricstest.Value(t, reg, "videocall_queue_full_total"); got != 5 {
		t.Errorf("queue_full_total depois = %v, quero 5", got)
	}
}

func TestRegisterQueue_nuloEDiscardNaoFazemNada(t *testing.T) {
	var m *metrics.Metrics
	m.RegisterQueue(&filaFalsa{})
	metrics.Discard().RegisterQueue(&filaFalsa{})
}
