package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/livekit/protocol/auth"
	"github.com/livekit/protocol/livekit"
	"github.com/prometheus/client_golang/prometheus"
	"google.golang.org/protobuf/encoding/protojson"

	"videocall/internal/config"
	"videocall/internal/errtrack/errtracktest"
	"videocall/internal/metrics"
	"videocall/internal/metrics/metricstest"
	"videocall/internal/store"
	"videocall/internal/worker"
)

func testCfg() config.Config {
	return config.Config{
		LiveKitURL: "wss://x.livekit.cloud", APIKey: "devkey", APISecret: "secret-secret-secret-secret-1234",
		RoomName: "sala", RoomPassword: "segredo", AllowedOrigin: "http://app.test",
		AdminPassword: "senha-admin", AdminJWTSecret: "0123456789abcdef0123456789abcdef",
	}
}

type app struct {
	h   http.Handler
	st  *store.Store
	q   *worker.Queue
	buf *bytes.Buffer
	reg *prometheus.Registry
}

func newApp(t *testing.T) *app {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	cfg := testCfg()
	if _, err := st.CreateRoom(context.Background(), cfg.RoomName, "Sala", cfg.RoomPassword, 0); err != nil {
		t.Fatal(err)
	}
	buf := &bytes.Buffer{}
	log := slog.New(slog.NewTextHandler(buf, nil))
	q := worker.NewQueue(16)
	reg := metrics.NewRegistry()
	m := metrics.New(reg)
	registerMetrics(m, st, q)
	return &app{h: newServer(testCfg(), st, q, nil, log, m), st: st, q: q, buf: buf, reg: reg}
}

func (a *app) do(method, target, bearer, body string, hdr ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	rec := httptest.NewRecorder()
	a.h.ServeHTTP(rec, req)
	return rec
}

func TestNewServer_rotasExistemEProtegidas(t *testing.T) {
	a := newApp(t)
	cases := []struct {
		method, path string
		want         int
	}{
		{"POST", "/api/token", http.StatusBadRequest},
		{"POST", "/api/events", http.StatusUnauthorized},
		{"POST", "/api/admin/login", http.StatusBadRequest},
		{"GET", "/api/admin/sessions", http.StatusUnauthorized},
		{"GET", "/api/admin/sessions/1/events", http.StatusUnauthorized},
		{"POST", "/api/livekit/webhook", http.StatusUnauthorized},
		{"GET", "/healthz", http.StatusOK},
		{"GET", "/readyz", http.StatusOK},
	}
	for _, c := range cases {
		if rec := a.do(c.method, c.path, "", ""); rec.Code != c.want {
			t.Errorf("%s %s: status %d, queria %d", c.method, c.path, rec.Code, c.want)
		}
	}
}

func TestNewServer_readyzFalhaComBancoFechado(t *testing.T) {
	a := newApp(t)
	a.st.Close()
	if rec := a.do("GET", "/readyz", "", ""); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status %d, queria 503", rec.Code)
	}
	if rec := a.do("GET", "/healthz", "", ""); rec.Code != http.StatusOK {
		t.Fatalf("/healthz deve continuar 200, veio %d", rec.Code)
	}
}

func TestNewServer_corsNasRotasDoNavegadorENaoNoWebhook(t *testing.T) {
	a := newApp(t)
	for _, path := range []string{"/api/token", "/api/events", "/api/admin/login", "/api/admin/sessions", "/api/admin/sessions/1/events"} {
		rec := a.do("OPTIONS", path, "", "", "Origin", "http://app.test")
		if rec.Code != http.StatusNoContent {
			t.Errorf("preflight %s: status %d, queria 204", path, rec.Code)
			continue
		}
		if !strings.Contains(rec.Header().Get("Access-Control-Allow-Headers"), "Authorization") {
			t.Errorf("preflight %s sem Authorization nos cabeçalhos permitidos", path)
		}
	}
	rec := a.do("OPTIONS", "/api/livekit/webhook", "", "", "Origin", "http://app.test")
	if rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Error("o webhook não deve ter CORS")
	}
}

func TestNewServer_loginDoAdminTemLimiteMaisRigido(t *testing.T) {
	a := newApp(t)
	var last int
	for i := 0; i < 6; i++ {
		last = a.do("POST", "/api/admin/login", "", `{"password":"errada"}`).Code
	}
	if last != http.StatusTooManyRequests {
		t.Fatalf("6ª tentativa: status %d, queria 429", last)
	}
}

func TestNewServer_registraRequisicoes(t *testing.T) {
	a := newApp(t)
	a.do("GET", "/healthz", "", "")
	if out := a.buf.String(); !strings.Contains(out, "path=/healthz") || !strings.Contains(out, "status=200") {
		t.Fatalf("log: %q", out)
	}
}

// --- ponta a ponta: webhook + navegador -> worker -> lista do admin ---

func signedWebhook(t *testing.T, cfg config.Config, ev *livekit.WebhookEvent) *http.Request {
	t.Helper()
	body, err := protojson.Marshal(ev)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(body)
	jwt, err := auth.NewAccessToken(cfg.APIKey, cfg.APISecret).SetValidFor(5 * time.Minute).
		SetSha256(base64.StdEncoding.EncodeToString(sum[:])).ToJWT()
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/livekit/webhook", bytes.NewReader(body))
	req.Header.Set("Authorization", jwt)
	return req
}

func TestEndToEnd_sessaoApareceNaListaDoAdmin(t *testing.T) {
	a := newApp(t)
	cfg := testCfg()
	log := slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
	proc := &worker.Processor{Store: a.st, Log: log}
	runner := &worker.Runner{Store: a.st, Proc: proc, Queue: a.q, SweepEvery: 20 * time.Millisecond, Log: log}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { runner.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })

	joined := time.Now().Add(-time.Minute).Truncate(time.Second)
	lkEvent := func(id, typ string, at time.Time) *livekit.WebhookEvent {
		return &livekit.WebhookEvent{
			Event: typ, Id: id, CreatedAt: at.Unix(), Room: &livekit.Room{Name: cfg.RoomName},
			Participant: &livekit.ParticipantInfo{Sid: "PA_1", Identity: "Rafa-ab12", Name: "Rafa", JoinedAtMs: joined.UnixMilli()},
		}
	}
	serve := func(req *http.Request) int {
		rec := httptest.NewRecorder()
		a.h.ServeHTTP(rec, req)
		return rec.Code
	}

	if c := serve(signedWebhook(t, cfg, lkEvent("e1", "participant_joined", joined))); c != http.StatusOK {
		t.Fatalf("joined: status %d", c)
	}
	roomTok, _ := auth.NewAccessToken(cfg.APIKey, cfg.APISecret).
		SetVideoGrant(&auth.VideoGrant{RoomJoin: true, Room: cfg.RoomName}).SetIdentity("Rafa-ab12").ToJWT()
	body := fmt.Sprintf(`{"events":[{"id":"b1","type":"reconnected","at":%d,"detail":{}}]}`, time.Now().UnixMilli())
	if rec := a.do("POST", "/api/events", roomTok, body); rec.Code != http.StatusAccepted {
		t.Fatalf("events: status %d: %s", rec.Code, rec.Body.String())
	}
	left := joined.Add(45 * time.Second)
	if c := serve(signedWebhook(t, cfg, lkEvent("e2", "participant_left", left))); c != http.StatusOK {
		t.Fatalf("left: status %d", c)
	}

	login := a.do("POST", "/api/admin/login", "", `{"password":"senha-admin"}`)
	var lr struct{ Token string }
	json.Unmarshal(login.Body.Bytes(), &lr)
	if login.Code != http.StatusOK || lr.Token == "" {
		t.Fatalf("login: %d %s", login.Code, login.Body.String())
	}

	deadline := time.Now().Add(5 * time.Second)
	for {
		rec := a.do("GET", "/api/admin/sessions", lr.Token, "")
		var out struct {
			Sessions []struct {
				Name       string `json:"name"`
				JoinedAt   int64  `json:"joined_at"`
				LeftAt     *int64 `json:"left_at"`
				EndReason  string `json:"end_reason"`
				Reconnects int    `json:"reconnects"`
			} `json:"sessions"`
		}
		json.Unmarshal(rec.Body.Bytes(), &out)
		if len(out.Sessions) == 1 && out.Sessions[0].LeftAt != nil && out.Sessions[0].Reconnects == 1 {
			s := out.Sessions[0]
			if s.Name != "Rafa" || s.EndReason != "left" || s.JoinedAt != joined.UnixMilli() || *s.LeftAt != left.UnixMilli() {
				t.Fatalf("sessão: %+v", s)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("a sessão completa não apareceu na lista: %s", rec.Body.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestNewServer_contaRequisicoesPorRota(t *testing.T) {
	a := newApp(t)
	a.do("GET", "/healthz", "", "")
	a.do("GET", "/api/admin/sessions/42/events", "", "")
	if got := metricstest.Value(t, a.reg, "videocall_http_requests_total", "route", "/healthz", "method", "GET", "code", "200"); got != 1 {
		t.Errorf("/healthz = %v, quero 1", got)
	}
	// O id da sessão não pode virar rótulo: a rota é o padrão do mux.
	if got := metricstest.Value(t, a.reg, "videocall_http_requests_total", "route", "/api/admin/sessions/{id}/events", "code", "401"); got != 1 {
		t.Errorf("rota com {id} = %v, quero 1 em 401", got)
	}
}

func TestIsLoopbackAddr(t *testing.T) {
	cases := map[string]bool{
		"127.0.0.1:9090": true,
		"[::1]:9090":     true,
		"localhost:9090": true,
		":9090":          false,
		"0.0.0.0:9090":   false,
		"[::]:9090":      false,
		"192.168.0.5:90": false,
		"10.0.0.1:9090":  false,
		"sem-porta":      false,
		"":               false,
	}
	for addr, want := range cases {
		if got := isLoopbackAddr(addr); got != want {
			t.Errorf("isLoopbackAddr(%q) = %v, quero %v", addr, got, want)
		}
	}
}

func TestServeInternal_portaOcupadaSoRegistraErro(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	buf := &bytes.Buffer{}
	log := slog.New(slog.NewTextHandler(buf, nil))
	srv := &http.Server{Addr: busy.Addr().String(), Handler: http.NotFoundHandler()}
	serveInternal(srv, log) // deve voltar sem panic e sem encerrar o processo
	if !strings.Contains(buf.String(), "métricas") || !strings.Contains(buf.String(), "level=ERROR") {
		t.Fatalf("esperava um erro registrado no log, mas o log é: %q", buf.String())
	}
}

func TestServeInternal_fechamentoNormalNaoEErro(t *testing.T) {
	buf := &bytes.Buffer{}
	log := slog.New(slog.NewTextHandler(buf, nil))
	srv := &http.Server{Addr: "127.0.0.1:0", Handler: http.NotFoundHandler()}
	done := make(chan struct{})
	go func() { serveInternal(srv, log); close(done) }()
	time.Sleep(50 * time.Millisecond)
	srv.Close()
	<-done
	if buf.Len() != 0 {
		t.Fatalf("fechar o servidor não é erro, mas o log tem: %q", buf.String())
	}
}

func TestNewServer_publicoNaoServeMetricsNemPprof(t *testing.T) {
	a := newApp(t)
	for _, path := range []string{"/metrics", "/debug/pprof/", "/debug/pprof/heap", "/debug/pprof/profile"} {
		if rec := a.do("GET", path, "", ""); rec.Code != http.StatusNotFound {
			t.Errorf("%s no servidor público: status %d, quero 404", path, rec.Code)
		}
	}
}

func TestMetricas_pontaAPontaSemDadosSensiveis(t *testing.T) {
	a := newApp(t)
	cfg := testCfg()
	joined := time.Now().Add(-time.Minute).Truncate(time.Second)
	ev := &livekit.WebhookEvent{
		Event: "participant_joined", Id: "e1", CreatedAt: joined.Unix(), Room: &livekit.Room{Name: cfg.RoomName},
		Participant: &livekit.ParticipantInfo{Sid: "PA_secreto1", Identity: "Rafa-ab12", Name: "Rafa", JoinedAtMs: joined.UnixMilli()},
	}
	rec := httptest.NewRecorder()
	a.h.ServeHTTP(rec, signedWebhook(t, cfg, ev))
	if rec.Code != http.StatusOK {
		t.Fatalf("webhook: status %d", rec.Code)
	}
	roomTok, _ := auth.NewAccessToken(cfg.APIKey, cfg.APISecret).
		SetVideoGrant(&auth.VideoGrant{RoomJoin: true, Room: cfg.RoomName}).SetIdentity("Rafa-ab12").ToJWT()
	body := fmt.Sprintf(`{"events":[{"id":"b1","type":"media_error","at":%d,"detail":{"kind":"camera"}}]}`, time.Now().UnixMilli())
	if r := a.do("POST", "/api/events", roomTok, body); r.Code != http.StatusAccepted {
		t.Fatalf("events: status %d", r.Code)
	}
	a.do("POST", "/api/admin/login", "", `{"password":"senha-admin"}`)

	scrape := httptest.NewRecorder()
	metrics.NewInternalHandler(a.reg).ServeHTTP(scrape, httptest.NewRequest("GET", "/metrics", nil))
	out := scrape.Body.String()

	for _, want := range []string{
		`videocall_webhook_events_total{result="stored",type="participant_joined"} 1`,
		`videocall_browser_events_total{result="stored",type="media_error"} 1`,
		`videocall_admin_logins_total{result="success"} 1`,
		`videocall_http_requests_total{code="202",method="POST",route="/api/events"} 1`,
		"videocall_outbox_pending 2", // ninguém está processando: os dois eventos seguem pendentes
		"videocall_sessions_open 0",
		"videocall_queue_depth 2",
		"go_goroutines",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("a saída não contém %q", want)
		}
	}
	for _, secret := range []string{"Rafa", "ab12", "PA_secreto1", roomTok, "senha-admin", cfg.APISecret, cfg.RoomPassword} {
		if strings.Contains(out, secret) {
			t.Errorf("a saída de /metrics vazou %q", secret)
		}
	}
}

func TestNewServer_comSentryLigadoMantemRotaNasMetricas(t *testing.T) {
	errtracktest.Enable(t) // antes de newApp: o middleware decide a cada requisição
	a := newApp(t)
	a.do("GET", "/healthz", "", "")
	a.do("GET", "/api/admin/sessions/42/events", "", "")
	if got := metricstest.Value(t, a.reg, "videocall_http_requests_total", "route", "/healthz", "code", "200"); got != 1 {
		t.Errorf("/healthz = %v, quero 1", got)
	}
	if got := metricstest.Value(t, a.reg, "videocall_http_requests_total", "route", "/api/admin/sessions/{id}/events"); got != 1 {
		t.Errorf("rota com {id} = %v, quero 1", got)
	}
	if got := metricstest.Value(t, a.reg, "videocall_http_requests_total", "route", "unmatched"); got != 0 {
		t.Errorf("unmatched = %v, quero 0: o Sentry está por dentro das métricas?", got)
	}
}

func TestNewServer_comSentryLigadoNaoMudaRespostas(t *testing.T) {
	errtracktest.Enable(t)
	a := newApp(t)
	cases := []struct {
		method, path string
		want         int
	}{
		{"POST", "/api/token", http.StatusBadRequest},
		{"POST", "/api/events", http.StatusUnauthorized},
		{"POST", "/api/admin/login", http.StatusBadRequest},
		{"GET", "/api/admin/sessions", http.StatusUnauthorized},
		{"POST", "/api/livekit/webhook", http.StatusUnauthorized},
		{"GET", "/healthz", http.StatusOK},
		{"GET", "/readyz", http.StatusOK},
		{"GET", "/metrics", http.StatusNotFound},
	}
	for _, c := range cases {
		if rec := a.do(c.method, c.path, "", ""); rec.Code != c.want {
			t.Errorf("%s %s: status %d, queria %d", c.method, c.path, rec.Code, c.want)
		}
	}
}
