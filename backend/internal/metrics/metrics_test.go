package metrics_test

import (
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"videocall/internal/metrics"
	"videocall/internal/metrics/metricstest"
)

func usarTudo(m *metrics.Metrics) {
	m.ObserveHTTP("/healthz", "GET", 200, 5*time.Millisecond)
	m.WebhookEvent("participant_joined", metrics.ResultStored)
	m.BrowserEvent("reconnected", metrics.ResultStored)
	m.BrowserBatchRejected(metrics.ReasonAuth)
	m.EventApplied("participant_joined", metrics.ResultApplied, 2*time.Millisecond)
	m.SessionsTimedOut(1)
	m.SessionsPurged(2)
	m.AdminLogin(metrics.ResultSuccess)
	m.ReconcileRun(true, time.Unix(1_700_000_000, 0))
	m.ReconcileClosed(3)
}

func TestNew_registraAsMetricasDoProjeto(t *testing.T) {
	reg := prometheus.NewRegistry()
	usarTudo(metrics.New(reg))

	want := []string{
		"videocall_http_requests_total",
		"videocall_http_request_duration_seconds",
		"videocall_webhook_events_total",
		"videocall_browser_events_total",
		"videocall_browser_batches_rejected_total",
		"videocall_events_applied_total",
		"videocall_event_apply_duration_seconds",
		"videocall_sessions_timed_out_total",
		"videocall_purged_sessions_total",
		"videocall_admin_logins_total",
		"videocall_reconcile_runs_total",
		"videocall_reconcile_sessions_closed_total",
		"videocall_reconcile_last_success_timestamp_seconds",
	}
	families, err := reg.Gather()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, f := range families {
		got[f.GetName()] = true
	}
	for _, name := range want {
		if !got[name] {
			t.Errorf("métrica %s não registrada", name)
		}
	}
}

func TestNew_valoresEmCadaMetodo(t *testing.T) {
	reg := prometheus.NewRegistry()
	usarTudo(metrics.New(reg))

	checks := []struct {
		name   string
		labels []string
		want   float64
	}{
		{"videocall_http_requests_total", []string{"route", "/healthz", "method", "GET", "code", "200"}, 1},
		{"videocall_http_request_duration_seconds", []string{"route", "/healthz"}, 1},
		{"videocall_webhook_events_total", []string{"type", "participant_joined", "result", "stored"}, 1},
		{"videocall_browser_events_total", []string{"type", "reconnected", "result", "stored"}, 1},
		{"videocall_browser_batches_rejected_total", []string{"reason", "auth"}, 1},
		{"videocall_events_applied_total", []string{"type", "participant_joined", "result", "applied"}, 1},
		{"videocall_event_apply_duration_seconds", nil, 1},
		{"videocall_sessions_timed_out_total", nil, 1},
		{"videocall_purged_sessions_total", nil, 2},
		{"videocall_admin_logins_total", []string{"result", "success"}, 1},
		{"videocall_reconcile_runs_total", []string{"result", "ok"}, 1},
		{"videocall_reconcile_sessions_closed_total", nil, 3},
		{"videocall_reconcile_last_success_timestamp_seconds", nil, 1_700_000_000},
	}
	for _, c := range checks {
		if got := metricstest.Value(t, reg, c.name, c.labels...); got != c.want {
			t.Errorf("%s%v = %v, quero %v", c.name, c.labels, got, c.want)
		}
	}
}

// Um contador só nasce no primeiro Inc: o Prometheus não vê o salto de "ausente"
// para 1, então increase() perderia o primeiro erro depois de um reinício. As
// séries de erro e de recusa já existem, com 0, desde o começo.
func TestNew_seriesDeErroNascemComZero(t *testing.T) {
	reg := prometheus.NewRegistry()
	metrics.New(reg)
	for name, want := range map[string]int{
		"videocall_reconcile_runs_total":           2,  // ok, error
		"videocall_admin_logins_total":             2,  // success, failure
		"videocall_browser_batches_rejected_total": 3,  // auth, rate_limited, invalid
		"videocall_events_applied_total":           45, // 9 tipos x 5 resultados
	} {
		if got := metricstest.SeriesCount(t, reg, name); got != want {
			t.Errorf("%s: %d séries, quero %d", name, got, want)
		}
		if got := metricstest.Value(t, reg, name); got != 0 {
			t.Errorf("%s: soma %v, quero 0", name, got)
		}
	}
}

func TestNew_doisRegistrosIndependentes(t *testing.T) {
	a, b := prometheus.NewRegistry(), prometheus.NewRegistry()
	ma, mb := metrics.New(a), metrics.New(b)
	ma.AdminLogin(metrics.ResultFailure)
	if got := metricstest.Value(t, a, "videocall_admin_logins_total", "result", "failure"); got != 1 {
		t.Errorf("registro a = %v, quero 1", got)
	}
	if got := metricstest.Value(t, b, "videocall_admin_logins_total", "result", "failure"); got != 0 {
		t.Errorf("registro b = %v, quero 0", got)
	}
	_ = mb
}

func TestDiscard_naoQuebra(t *testing.T) {
	m := metrics.Discard()
	usarTudo(m)
	m.SessionsTimedOut(0)
}

func TestMetodosEmReceptorNulo(t *testing.T) {
	var m *metrics.Metrics
	usarTudo(m)
}

func TestSessionsTimedOut_ignoraNaoPositivo(t *testing.T) {
	reg := prometheus.NewRegistry()
	m := metrics.New(reg)
	m.SessionsTimedOut(0)
	m.SessionsPurged(-3)
	if got := metricstest.Value(t, reg, "videocall_sessions_timed_out_total"); got != 0 {
		t.Errorf("timed_out = %v, quero 0", got)
	}
	if got := metricstest.Value(t, reg, "videocall_purged_sessions_total"); got != 0 {
		t.Errorf("purged = %v, quero 0", got)
	}
}

func TestTypeLabel(t *testing.T) {
	for _, known := range []string{
		"participant_joined", "participant_left", "participant_connection_aborted",
		"reconnecting", "reconnected", "connection_quality", "media_error", "device_changed",
	} {
		if got := metrics.TypeLabel(known); got != known {
			t.Errorf("TypeLabel(%q) = %q", known, got)
		}
	}
	for _, unknown := range []string{"", "track_published", "Rafa-ab12", "x\ny"} {
		if got := metrics.TypeLabel(unknown); got != "other" {
			t.Errorf("TypeLabel(%q) = %q, quero other", unknown, got)
		}
	}
}

func TestMethodLabel(t *testing.T) {
	for _, known := range []string{"GET", "POST", "OPTIONS", "HEAD", "PUT", "DELETE", "PATCH"} {
		if got := metrics.MethodLabel(known); got != known {
			t.Errorf("MethodLabel(%q) = %q", known, got)
		}
	}
	for _, unknown := range []string{"", "FOO", "get", "PROPFIND"} {
		if got := metrics.MethodLabel(unknown); got != "other" {
			t.Errorf("MethodLabel(%q) = %q, quero other", unknown, got)
		}
	}
}

func TestObserveHTTP_rotaVaziaViraUnmatched(t *testing.T) {
	reg := prometheus.NewRegistry()
	metrics.New(reg).ObserveHTTP("", "FOO", 404, time.Millisecond)
	if got := metricstest.Value(t, reg, "videocall_http_requests_total", "route", "unmatched", "method", "other", "code", "404"); got != 1 {
		t.Errorf("série unmatched/other/404 = %v, quero 1", got)
	}
}

func TestNewRegistry_temGoEProcesso(t *testing.T) {
	reg := metrics.NewRegistry()
	if got := metricstest.Value(t, reg, "go_goroutines"); got < 1 {
		t.Errorf("go_goroutines = %v, quero >= 1", got)
	}
	families, err := reg.Gather()
	if err != nil {
		t.Fatal(err)
	}
	var process bool
	for _, f := range families {
		if f.GetName() == "process_start_time_seconds" || f.GetName() == "process_cpu_seconds_total" {
			process = true
		}
	}
	if !process {
		t.Log("coletor de processo sem métricas nesta plataforma (esperado fora de Linux/Windows)")
	}
}

func TestMetricstest_ausenteVale0EContaSeries(t *testing.T) {
	reg := prometheus.NewRegistry()
	m := metrics.New(reg)
	if got := metricstest.Value(t, reg, "videocall_nao_existe"); got != 0 {
		t.Errorf("série ausente = %v, quero 0", got)
	}
	m.WebhookEvent("participant_joined", metrics.ResultStored)
	m.WebhookEvent("participant_left", metrics.ResultStored)
	if got := metricstest.SeriesCount(t, reg, "videocall_webhook_events_total"); got != 2 {
		t.Errorf("SeriesCount = %d, quero 2", got)
	}
	if got := metricstest.Value(t, reg, "videocall_webhook_events_total", "result", "stored"); got != 2 {
		t.Errorf("soma por rótulo parcial = %v, quero 2", got)
	}
}

func TestReconcileRun_contaEGuardaUltimoSucesso(t *testing.T) {
	reg := prometheus.NewRegistry()
	m := metrics.New(reg)
	m.ReconcileRun(true, time.Unix(1_700_000_100, 0))
	m.ReconcileRun(false, time.Unix(1_700_000_900, 0)) // uma falha depois não mexe no último sucesso
	if got := metricstest.Value(t, reg, "videocall_reconcile_runs_total", "result", "ok"); got != 1 {
		t.Errorf("ok = %v, quero 1", got)
	}
	if got := metricstest.Value(t, reg, "videocall_reconcile_runs_total", "result", "error"); got != 1 {
		t.Errorf("error = %v, quero 1", got)
	}
	if got := metricstest.Value(t, reg, "videocall_reconcile_last_success_timestamp_seconds"); got != 1_700_000_100 {
		t.Errorf("último sucesso = %v, quero 1700000100", got)
	}
}

func TestReconcileClosed_somaEIgnoraNaoPositivo(t *testing.T) {
	reg := prometheus.NewRegistry()
	m := metrics.New(reg)
	m.ReconcileClosed(3)
	m.ReconcileClosed(0)
	m.ReconcileClosed(-2)
	if got := metricstest.Value(t, reg, "videocall_reconcile_sessions_closed_total"); got != 3 {
		t.Errorf("closed = %v, quero 3", got)
	}
}

func TestReconcile_semSucessoAindaNaoHaTimestamp(t *testing.T) {
	reg := prometheus.NewRegistry()
	m := metrics.New(reg)
	m.ReconcileRun(false, time.Unix(1_700_000_900, 0))
	if got := metricstest.Value(t, reg, "videocall_reconcile_last_success_timestamp_seconds"); got != 0 {
		t.Errorf("sem sucesso o gauge deveria ser 0, é %v", got)
	}
}
