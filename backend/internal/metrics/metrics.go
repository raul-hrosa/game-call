// Package metrics reúne as métricas Prometheus do servidor. Todas vivem num
// registro próprio e chegam aos componentes por injeção de um *Metrics, sem
// estado global. Um *Metrics nulo é válido e não faz nada.
package metrics

import (
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// Resultados e motivos usados como valores de rótulo.
const (
	ResultStored    = "stored"
	ResultDuplicate = "duplicate"
	ResultIgnored   = "ignored"
	ResultRejected  = "rejected"
	ResultApplied   = "applied"
	ResultWaiting   = "waiting"
	ResultOrphaned  = "orphaned"
	ResultError     = "error"
	ResultSuccess   = "success"
	ResultFailure   = "failure"

	ReasonAuth        = "auth"
	ReasonRateLimited = "rate_limited"
	ReasonInvalid     = "invalid"
)

const (
	otherLabel     = "other"
	unmatchedRoute = "unmatched"
)

var knownTypes = map[string]bool{
	"participant_joined":             true,
	"participant_left":               true,
	"participant_connection_aborted": true,
	"reconnecting":                   true,
	"reconnected":                    true,
	"connection_quality":             true,
	"media_error":                    true,
	"device_changed":                 true,
}

var knownMethods = map[string]bool{
	"GET": true, "POST": true, "OPTIONS": true, "HEAD": true,
	"PUT": true, "DELETE": true, "PATCH": true,
}

// TypeLabel limita o rótulo "type" aos tipos de evento conhecidos.
func TypeLabel(t string) string {
	if knownTypes[t] {
		return t
	}
	return otherLabel
}

// MethodLabel limita o rótulo "method" aos métodos HTTP conhecidos.
func MethodLabel(m string) string {
	if knownMethods[m] {
		return m
	}
	return otherLabel
}

// NewRegistry cria o registro do servidor, já com os coletores de Go e do processo.
func NewRegistry() *prometheus.Registry {
	reg := prometheus.NewRegistry()
	reg.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
	)
	return reg
}

// Metrics guarda as métricas do projeto.
type Metrics struct {
	reg prometheus.Registerer // nil em Discard

	httpRequests       *prometheus.CounterVec
	httpDuration       *prometheus.HistogramVec
	webhookEvents      *prometheus.CounterVec
	browserEvents      *prometheus.CounterVec
	browserRejected    *prometheus.CounterVec
	eventsApplied      *prometheus.CounterVec
	eventApplyDuration prometheus.Histogram
	sessionsTimedOut   prometheus.Counter
	sessionsPurged     prometheus.Counter
	adminLogins        *prometheus.CounterVec
	dbStatsErrors      prometheus.Counter

	reconcileRuns        *prometheus.CounterVec
	reconcileClosed      prometheus.Counter
	reconcileLastSuccess prometheus.Gauge
}

// New cria as métricas e as registra em reg.
func New(reg prometheus.Registerer) *Metrics {
	return build(reg, promauto.With(reg))
}

// Discard cria métricas que não estão em nenhum registro. Serve a quem quer
// usar a API sem expor nada.
func Discard() *Metrics {
	return build(nil, promauto.With(nil))
}

func build(reg prometheus.Registerer, f promauto.Factory) *Metrics {
	m := newMetrics(reg, f)
	m.initSeries()
	return m
}

// initSeries cria, com zero, as séries de rótulos conhecidos que contam erros e
// recusas, para o Prometheus enxergar o primeiro incremento (ver o teste).
func (m *Metrics) initSeries() {
	for _, r := range []string{"ok", ResultError} {
		m.reconcileRuns.WithLabelValues(r)
	}
	for _, r := range []string{ResultSuccess, ResultFailure} {
		m.adminLogins.WithLabelValues(r)
	}
	for _, r := range []string{ReasonAuth, ReasonRateLimited, ReasonInvalid} {
		m.browserRejected.WithLabelValues(r)
	}
	types := []string{otherLabel}
	for t := range knownTypes {
		types = append(types, t)
	}
	for _, t := range types {
		for _, r := range []string{ResultApplied, ResultWaiting, ResultOrphaned, ResultIgnored, ResultError} {
			m.eventsApplied.WithLabelValues(t, r)
		}
	}
}

func newMetrics(reg prometheus.Registerer, f promauto.Factory) *Metrics {
	return &Metrics{
		reg: reg,
		httpRequests: f.NewCounterVec(prometheus.CounterOpts{
			Name: "videocall_http_requests_total",
			Help: "Requisições HTTP atendidas, por rota (padrão do mux), método e status.",
		}, []string{"route", "method", "code"}),
		httpDuration: f.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "videocall_http_request_duration_seconds",
			Help:    "Duração das requisições HTTP, por rota.",
			Buckets: prometheus.DefBuckets,
		}, []string{"route"}),
		webhookEvents: f.NewCounterVec(prometheus.CounterOpts{
			Name: "videocall_webhook_events_total",
			Help: "Webhooks do LiveKit recebidos, por tipo e resultado.",
		}, []string{"type", "result"}),
		browserEvents: f.NewCounterVec(prometheus.CounterOpts{
			Name: "videocall_browser_events_total",
			Help: "Eventos enviados pelo navegador, por tipo e resultado.",
		}, []string{"type", "result"}),
		browserRejected: f.NewCounterVec(prometheus.CounterOpts{
			Name: "videocall_browser_batches_rejected_total",
			Help: "Lotes de eventos do navegador recusados, por motivo.",
		}, []string{"reason"}),
		eventsApplied: f.NewCounterVec(prometheus.CounterOpts{
			Name: "videocall_events_applied_total",
			Help: "Eventos tratados pelo worker, por tipo e resultado.",
		}, []string{"type", "result"}),
		eventApplyDuration: f.NewHistogram(prometheus.HistogramOpts{
			Name:    "videocall_event_apply_duration_seconds",
			Help:    "Tempo que o worker leva para tratar um evento.",
			Buckets: []float64{.001, .0025, .005, .01, .025, .05, .1, .25, .5, 1},
		}),
		sessionsTimedOut: f.NewCounter(prometheus.CounterOpts{
			Name: "videocall_sessions_timed_out_total",
			Help: "Sessões fechadas por timeout pelo reaper.",
		}),
		reconcileRuns: f.NewCounterVec(prometheus.CounterOpts{
			Name: "videocall_reconcile_runs_total",
			Help: "Passadas da reconciliação com o LiveKit, por resultado (ok ou error).",
		}, []string{"result"}),
		reconcileClosed: f.NewCounter(prometheus.CounterOpts{
			Name: "videocall_reconcile_sessions_closed_total",
			Help: "Sessões fechadas como estimadas pela reconciliação.",
		}),
		reconcileLastSuccess: f.NewGauge(prometheus.GaugeOpts{
			Name: "videocall_reconcile_last_success_timestamp_seconds",
			Help: "Quando a última passada da reconciliação terminou sem erro (Unix, segundos).",
		}),
		sessionsPurged: f.NewCounter(prometheus.CounterOpts{
			Name: "videocall_purged_sessions_total",
			Help: "Sessões apagadas pela retenção.",
		}),
		adminLogins: f.NewCounterVec(prometheus.CounterOpts{
			Name: "videocall_admin_logins_total",
			Help: "Logins de administrador, por resultado.",
		}, []string{"result"}),
		// Fora do registro: quem o expõe é o coletor do banco (RegisterDB), na
		// mesma coleta em que o erro acontece.
		dbStatsErrors: promauto.With(nil).NewCounter(prometheus.CounterOpts{
			Name: "videocall_db_stats_errors_total",
			Help: "Falhas ao consultar as estatísticas do banco na coleta.",
		}),
	}
}

// ObserveHTTP registra uma requisição atendida. route é o padrão do mux; vazio vira "unmatched".
func (m *Metrics) ObserveHTTP(route, method string, code int, d time.Duration) {
	if m == nil {
		return
	}
	if route == "" {
		route = unmatchedRoute
	}
	m.httpRequests.WithLabelValues(route, MethodLabel(method), strconv.Itoa(code)).Inc()
	m.httpDuration.WithLabelValues(route).Observe(d.Seconds())
}

// WebhookEvent conta um webhook do LiveKit.
func (m *Metrics) WebhookEvent(typ, result string) {
	if m == nil {
		return
	}
	m.webhookEvents.WithLabelValues(TypeLabel(typ), result).Inc()
}

// BrowserEvent conta um evento enviado pelo navegador.
func (m *Metrics) BrowserEvent(typ, result string) {
	if m == nil {
		return
	}
	m.browserEvents.WithLabelValues(TypeLabel(typ), result).Inc()
}

// BrowserBatchRejected conta um lote de eventos do navegador recusado.
func (m *Metrics) BrowserBatchRejected(reason string) {
	if m == nil {
		return
	}
	m.browserRejected.WithLabelValues(reason).Inc()
}

// EventApplied conta um evento tratado pelo worker e o tempo que levou.
func (m *Metrics) EventApplied(typ, result string, d time.Duration) {
	if m == nil {
		return
	}
	m.eventsApplied.WithLabelValues(TypeLabel(typ), result).Inc()
	m.eventApplyDuration.Observe(d.Seconds())
}

// SessionsTimedOut soma n sessões fechadas por timeout. n <= 0 é ignorado.
func (m *Metrics) SessionsTimedOut(n int64) {
	if m == nil || n <= 0 {
		return
	}
	m.sessionsTimedOut.Add(float64(n))
}

// ReconcileRun conta uma passada da reconciliação. Se ok, guarda at como o
// último sucesso; uma falha não mexe nele.
func (m *Metrics) ReconcileRun(ok bool, at time.Time) {
	if m == nil {
		return
	}
	if !ok {
		m.reconcileRuns.WithLabelValues(ResultError).Inc()
		return
	}
	m.reconcileRuns.WithLabelValues("ok").Inc()
	m.reconcileLastSuccess.Set(float64(at.Unix()))
}

// ReconcileClosed soma n sessões fechadas pela reconciliação. n <= 0 é ignorado.
func (m *Metrics) ReconcileClosed(n int64) {
	if m == nil || n <= 0 {
		return
	}
	m.reconcileClosed.Add(float64(n))
}

// SessionsPurged soma n sessões apagadas pela retenção. n <= 0 é ignorado.
func (m *Metrics) SessionsPurged(n int64) {
	if m == nil || n <= 0 {
		return
	}
	m.sessionsPurged.Add(float64(n))
}

// AdminLogin conta uma tentativa de login de administrador.
func (m *Metrics) AdminLogin(result string) {
	if m == nil {
		return
	}
	m.adminLogins.WithLabelValues(result).Inc()
}
