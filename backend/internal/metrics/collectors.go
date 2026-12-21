package metrics

import (
	"context"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// dbTimeout limita a consulta ao banco feita a cada coleta.
var dbTimeout = 2 * time.Second

// DBStats é o que o coletor do banco precisa saber a cada coleta.
type DBStats struct {
	Pending          int64
	OldestPendingAge time.Duration // 0 quando não há pendentes
	OpenSessions     int64
}

// RegisterDB registra um coletor que, a cada coleta, chama fn uma vez (com
// timeout) e emite os medidores do banco. Se fn falha, as três amostras somem
// e videocall_db_stats_errors_total sobe. Não faz nada num *Metrics nulo ou
// criado por Discard.
func (m *Metrics) RegisterDB(fn func(ctx context.Context) (DBStats, error)) {
	if m == nil || m.reg == nil {
		return
	}
	m.reg.MustRegister(&dbCollector{
		fn:      fn,
		errs:    m.dbStatsErrors,
		pending: prometheus.NewDesc("videocall_outbox_pending", "Eventos gravados e ainda não processados pelo worker.", nil, nil),
		oldest:  prometheus.NewDesc("videocall_outbox_oldest_pending_age_seconds", "Idade em segundos do evento pendente mais antigo (0 se não há).", nil, nil),
		open:    prometheus.NewDesc("videocall_sessions_open", "Sessões abertas agora (pessoas online).", nil, nil),
	})
}

type dbCollector struct {
	fn                    func(ctx context.Context) (DBStats, error)
	errs                  prometheus.Counter
	pending, oldest, open *prometheus.Desc
}

func (c *dbCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- c.pending
	ch <- c.oldest
	ch <- c.open
	c.errs.Describe(ch)
}

func (c *dbCollector) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), dbTimeout)
	defer cancel()
	st, err := c.fn(ctx)
	if err != nil {
		c.errs.Inc()
	} else {
		ch <- prometheus.MustNewConstMetric(c.pending, prometheus.GaugeValue, float64(st.Pending))
		ch <- prometheus.MustNewConstMetric(c.oldest, prometheus.GaugeValue, st.OldestPendingAge.Seconds())
		ch <- prometheus.MustNewConstMetric(c.open, prometheus.GaugeValue, float64(st.OpenSessions))
	}
	// O contador sai na mesma coleta em que o erro acontece.
	c.errs.Collect(ch)
}

// RegisterQueue registra o tamanho da fila (medidor) e quantas vezes ela
// estava cheia (contador), lidos da própria fila a cada coleta. Não faz nada
// num *Metrics nulo ou criado por Discard.
func (m *Metrics) RegisterQueue(q interface {
	Len() int
	FullCount() uint64
}) {
	if m == nil || m.reg == nil {
		return
	}
	m.reg.MustRegister(
		prometheus.NewGaugeFunc(prometheus.GaugeOpts{
			Name: "videocall_queue_depth",
			Help: "Ids de eventos esperando na fila em memória.",
		}, func() float64 { return float64(q.Len()) }),
		prometheus.NewCounterFunc(prometheus.CounterOpts{
			Name: "videocall_queue_full_total",
			Help: "Vezes em que um id não coube na fila (na chegada do evento ou na varredura) e ficou para a próxima varredura.",
		}, func() float64 { return float64(q.FullCount()) }),
	)
}
