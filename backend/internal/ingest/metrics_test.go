package ingest

import (
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"videocall/internal/metrics"
	"videocall/internal/metrics/metricstest"
)

func TestWebhook_contaGravadoDuplicadoIgnoradoERejeitado(t *testing.T) {
	cfg, st := testCfg(), openStore(t)
	reg := prometheus.NewRegistry()
	h := NewWebhookHandler(cfg, st, &fakeQ{}, slog.Default(), metrics.New(reg))

	serve(h, signedReq(t, cfg.APIKey, cfg.APISecret, lkEvent("e1", "participant_joined", "sala", "PA_1", "Rafa-1")))
	serve(h, signedReq(t, cfg.APIKey, cfg.APISecret, lkEvent("e1", "participant_joined", "sala", "PA_1", "Rafa-1"))) // reenvio
	serve(h, signedReq(t, cfg.APIKey, cfg.APISecret, lkEvent("e2", "track_published", "sala", "PA_1", "Rafa-1")))    // tipo ignorado
	serve(h, signedReq(t, cfg.APIKey, cfg.APISecret, lkEvent("e3", "participant_joined", "outra", "PA_2", "Ana-1"))) // outra sala
	serve(h, signedReq(t, cfg.APIKey, "outro-segredo-outro-segredo-123456", lkEvent("e4", "participant_joined", "sala", "PA_3", "Bia-1")))

	for _, c := range []struct {
		typ, result string
		want        float64
	}{
		{"participant_joined", "stored", 1},
		{"participant_joined", "duplicate", 1},
		{"other", "ignored", 1}, // track_published não está na lista de tipos conhecidos
		{"participant_joined", "ignored", 1},
		{"other", "rejected", 1},
	} {
		if got := metricstest.Value(t, reg, "videocall_webhook_events_total", "type", c.typ, "result", c.result); got != c.want {
			t.Errorf("webhook %s/%s = %v, quero %v", c.typ, c.result, got, c.want)
		}
	}
}

func TestEvents_contaPorTipoEResultado(t *testing.T) {
	cfg, st := testCfg(), openStore(t)
	reg := prometheus.NewRegistry()
	h := NewEventsHandler(cfg, st, &fakeQ{}, slog.Default(), metrics.New(reg))
	tok := roomToken(t, cfg.RoomName, "Rafa-1", time.Hour, cfg.APISecret)
	body := batch(evJSON("1", "reconnected", nowMs(), `{}`), evJSON("2", "media_error", nowMs(), `{"kind":"camera"}`))

	postEvents(h, tok, body)
	postEvents(h, tok, body) // reenvio do mesmo lote

	for _, typ := range []string{"reconnected", "media_error"} {
		for _, result := range []string{"stored", "duplicate"} {
			if got := metricstest.Value(t, reg, "videocall_browser_events_total", "type", typ, "result", result); got != 1 {
				t.Errorf("navegador %s/%s = %v, quero 1", typ, result, got)
			}
		}
	}
}

func TestEvents_contaLotesRecusados(t *testing.T) {
	cfg, st := testCfg(), openStore(t)
	reg := prometheus.NewRegistry()
	h := NewEventsHandler(cfg, st, &fakeQ{}, slog.Default(), metrics.New(reg))
	tok := roomToken(t, cfg.RoomName, "Rafa-1", time.Hour, cfg.APISecret)
	outraSala := roomToken(t, "outra", "Ana-1", time.Hour, cfg.APISecret)
	ok := batch(evJSON("1", "reconnected", nowMs(), `{}`))

	postEvents(h, "", ok)                                            // 401
	postEvents(h, outraSala, ok)                                     // 403
	postEvents(h, tok, `{nope`)                                      // 400
	postEvents(h, tok, batch(evJSON("1", "hackear", nowMs(), `{}`))) // 400

	// esgota o limite de uma identidade só para ver o 429
	limitado := roomToken(t, cfg.RoomName, "Bia-1", time.Hour, cfg.APISecret)
	for i := 0; i < 160; i++ {
		postEvents(h, limitado, batch(evJSON(fmt.Sprint("x", i), "reconnected", nowMs(), `{}`)))
	}

	if got := metricstest.Value(t, reg, "videocall_browser_batches_rejected_total", "reason", "auth"); got != 2 {
		t.Errorf("auth = %v, quero 2", got)
	}
	if got := metricstest.Value(t, reg, "videocall_browser_batches_rejected_total", "reason", "invalid"); got != 2 {
		t.Errorf("invalid = %v, quero 2", got)
	}
	if got := metricstest.Value(t, reg, "videocall_browser_batches_rejected_total", "reason", "rate_limited"); got < 1 {
		t.Errorf("rate_limited = %v, quero >= 1", got)
	}
}

func TestEvents_recusaPorMetodoNaoConta(t *testing.T) {
	cfg := testCfg()
	reg := prometheus.NewRegistry()
	h := NewEventsHandler(cfg, openStore(t), &fakeQ{}, slog.Default(), metrics.New(reg))
	rec := serveMethod(h, http.MethodGet)
	if rec != http.StatusMethodNotAllowed {
		t.Fatalf("status %d", rec)
	}
	// as séries de recusa existem com zero desde o início; o 405 não soma nenhuma
	if v := metricstest.Value(t, reg, "videocall_browser_batches_rejected_total"); v != 0 {
		t.Errorf("405 não é um lote recusado, mas a soma é %v", v)
	}
}

func serveMethod(h http.Handler, method string) int {
	return serve(h, mustReq(method)).Code
}

func mustReq(method string) *http.Request {
	r, _ := http.NewRequest(method, "/api/events", strings.NewReader(""))
	return r
}
