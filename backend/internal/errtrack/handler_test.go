package errtrack_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/getsentry/sentry-go"

	"videocall/internal/errtrack"
	"videocall/internal/errtrack/errtracktest"
)

type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time { return c.t }

type rig struct {
	log   *slog.Logger
	buf   *bytes.Buffer
	rec   *errtracktest.Recorder
	clock *fakeClock
}

func newRig(t *testing.T) *rig {
	t.Helper()
	rec := errtracktest.Enable(t)
	buf := &bytes.Buffer{}
	clock := &fakeClock{t: time.Unix(1_700_000_000, 0)}
	h := errtrack.NewHandlerWithClock(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug}), clock.now)
	return &rig{log: slog.New(h), buf: buf, rec: rec, clock: clock}
}

func slogCtx(t *testing.T, e *sentry.Event) map[string]any {
	t.Helper()
	c, ok := e.Contexts["slog"]
	if !ok {
		t.Fatalf("evento sem contexto slog: %+v", e.Contexts)
	}
	return c
}

func TestHandler_repassaTudoAoProximo(t *testing.T) {
	r := newRig(t)
	r.log.Info("uma info")
	r.log.Warn("um aviso")
	r.log.Error("um erro")
	for _, want := range []string{"uma info", "um aviso", "um erro"} {
		if !strings.Contains(r.buf.String(), want) {
			t.Errorf("o handler seguinte não recebeu %q: %s", want, r.buf.String())
		}
	}
}

func TestHandler_InfoEWarnNaoGeramEvento(t *testing.T) {
	r := newRig(t)
	r.log.Debug("d")
	r.log.Info("i")
	r.log.Warn("w")
	if n := len(r.rec.Events()); n != 0 {
		t.Fatalf("eventos = %d, quero 0", n)
	}
}

func TestHandler_ErrorGeraEventoComMensagemENivel(t *testing.T) {
	r := newRig(t)
	r.log.Error("abrir banco")
	evs := r.rec.Events()
	if len(evs) != 1 {
		t.Fatalf("eventos = %d, quero 1", len(evs))
	}
	e := evs[0]
	if e.Message != "abrir banco" || e.Level != sentry.LevelError {
		t.Errorf("message=%q level=%q", e.Message, e.Level)
	}
	if len(e.Fingerprint) != 1 || e.Fingerprint[0] != "abrir banco" {
		t.Errorf("fingerprint = %v, quero [abrir banco]", e.Fingerprint)
	}
}

func TestHandler_atributoErrViraExcecao(t *testing.T) {
	r := newRig(t)
	r.log.Error("fechar banco", "err", errors.New("banco fora"))
	e := r.rec.Events()[0]
	if len(e.Exception) != 1 || e.Exception[0].Value != "banco fora" {
		t.Fatalf("exceção: %+v", e.Exception)
	}
	if e.Exception[0].Stacktrace == nil {
		t.Error("a exceção deveria ter stacktrace")
	}
	if got := slogCtx(t, e)["err"]; got != "banco fora" {
		t.Errorf("contexto err = %v", got)
	}
}

func TestHandler_soAtributosPermitidos(t *testing.T) {
	r := newRig(t)
	r.log.Error("gravar webhook",
		"err", errors.New("falhou"), "type", "participant_joined", "raw_id", 7,
		"identity", "Rafa-ab12", "name", "Rafa Silva", "token", "tok-secreto", "password", "senha-secreta",
	)
	e := r.rec.Events()[0]
	ctx := slogCtx(t, e)
	for _, k := range []string{"err", "type", "raw_id"} {
		if _, ok := ctx[k]; !ok {
			t.Errorf("atributo permitido %q sumiu", k)
		}
	}
	for _, k := range []string{"identity", "name", "token", "password"} {
		if _, ok := ctx[k]; ok {
			t.Errorf("atributo proibido %q chegou ao evento", k)
		}
	}
	raw, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"Rafa-ab12", "Rafa Silva", "tok-secreto", "senha-secreta"} {
		if strings.Contains(string(raw), secret) {
			t.Errorf("o evento serializado vazou %q", secret)
		}
	}
}

func TestHandler_limiteDeUmEventoPorMinuto(t *testing.T) {
	r := newRig(t)
	for i := 0; i < 1000; i++ {
		r.log.Error("readyz: banco indisponível", "err", errors.New("fora"))
	}
	if n := len(r.rec.Events()); n != 1 {
		t.Fatalf("1000 erros iguais geraram %d eventos, quero 1", n)
	}
	r.log.Error("outra mensagem")
	if n := len(r.rec.Events()); n != 2 {
		t.Fatalf("mensagem diferente deveria gerar outro evento: %d", n)
	}
	r.clock.t = r.clock.t.Add(61 * time.Second)
	r.log.Error("readyz: banco indisponível", "err", errors.New("fora"))
	evs := r.rec.Events()
	if len(evs) != 3 {
		t.Fatalf("depois de 61 s: %d eventos, quero 3", len(evs))
	}
	if got := slogCtx(t, evs[2])["suprimidos"]; fmt.Sprint(got) != "999" {
		t.Errorf("suprimidos = %v, quero 999", got)
	}
	// o contador zera: o próximo, 61 s depois, não traz suprimidos
	r.clock.t = r.clock.t.Add(61 * time.Second)
	r.log.Error("readyz: banco indisponível")
	if _, ok := slogCtx(t, r.rec.Events()[3])["suprimidos"]; ok {
		t.Error("suprimidos deveria zerar depois de informado")
	}
}

func TestHandler_withAttrsEWithGroupMantemFiltro(t *testing.T) {
	r := newRig(t)
	r.log.With("identity", "Rafa-ab12", "type", "participant_left").Error("a")
	ctx := slogCtx(t, r.rec.Events()[0])
	if _, ok := ctx["identity"]; ok {
		t.Error("identity via With vazou")
	}
	if ctx["type"] != "participant_left" {
		t.Errorf("type via With = %v", ctx["type"])
	}

	r.log.WithGroup("g").Error("b", "err", "x", "identity", "y")
	ctx = slogCtx(t, r.rec.Events()[1])
	if ctx["g.err"] != "x" {
		t.Errorf("g.err = %v", ctx["g.err"])
	}
	if _, ok := ctx["g.identity"]; ok {
		t.Error("g.identity vazou")
	}

	r.log.Error("c", slog.Group("h", slog.String("count", "3"), slog.String("name", "Rafa")))
	ctx = slogCtx(t, r.rec.Events()[2])
	if ctx["h.count"] != "3" {
		t.Errorf("h.count = %v", ctx["h.count"])
	}
	if _, ok := ctx["h.name"]; ok {
		t.Error("h.name vazou")
	}
}

func TestHandler_semSentryLigadoSoRepassa(t *testing.T) {
	buf := &bytes.Buffer{}
	h := errtrack.NewHandler(slog.NewTextHandler(buf, nil))
	slog.New(h).Error("sem sentry", "err", errors.New("x"))
	if !strings.Contains(buf.String(), "sem sentry") {
		t.Fatalf("o handler seguinte não recebeu o registro: %q", buf.String())
	}
}

type panicTransport struct{}

func (panicTransport) Configure(sentry.ClientOptions)        {}
func (panicTransport) SendEvent(*sentry.Event)               { panic("transporte quebrou") }
func (panicTransport) Flush(time.Duration) bool              { return true }
func (panicTransport) FlushWithContext(context.Context) bool { return true }
func (panicTransport) Close()                                {}

func TestHandler_transporteQueQuebraNaoQuebraOLog(t *testing.T) {
	if _, on, err := errtrack.Init(errtrack.Options{DSN: "https://public@example.invalid/1", Transport: panicTransport{}}); err != nil || !on {
		t.Fatalf("on=%v err=%v", on, err)
	}
	t.Cleanup(errtrack.Disable)
	buf := &bytes.Buffer{}
	h := errtrack.NewHandler(slog.NewTextHandler(buf, nil))
	err := h.Handle(context.Background(), slog.NewRecord(time.Now(), slog.LevelError, "x", 0))
	if err != nil {
		t.Fatalf("Handle devolveu erro por causa do Sentry: %v", err)
	}
	if !strings.Contains(buf.String(), "msg=x") {
		t.Fatalf("o handler seguinte não recebeu o registro: %q", buf.String())
	}
}

func TestHandler_EnabledDelegaAoProximo(t *testing.T) {
	h := errtrack.NewHandler(slog.NewTextHandler(&bytes.Buffer{}, &slog.HandlerOptions{Level: slog.LevelWarn}))
	if h.Enabled(context.Background(), slog.LevelInfo) {
		t.Error("Info deveria estar desligado")
	}
	if !h.Enabled(context.Background(), slog.LevelError) {
		t.Error("Error deveria estar ligado")
	}
}
