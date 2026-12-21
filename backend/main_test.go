package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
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
	buf := &bytes.Buffer{}
	log := slog.New(slog.NewTextHandler(buf, nil))
	q := worker.NewQueue(16)
	reg := prometheus.NewRegistry()
	m := metrics.New(reg)
	return &app{h: newServer(testCfg(), st, q, log, m), st: st, q: q, buf: buf, reg: reg}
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
