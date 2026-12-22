package ingest

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/livekit/protocol/auth"
	"github.com/livekit/protocol/livekit"
	"google.golang.org/protobuf/encoding/protojson"

	"videocall/internal/config"
	"videocall/internal/store"
)

func testCfg() config.Config {
	return config.Config{
		LiveKitURL: "wss://x.livekit.cloud", APIKey: "devkey", APISecret: "secret-secret-secret-secret-1234",
		RoomName: "sala",
	}
}

func openStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.CreateRoom(context.Background(), "sala", "Sala", "segredo", 0); err != nil {
		t.Fatal(err)
	}
	return st
}

type fakeQ struct{ ids []int64 }

func (f *fakeQ) Enqueue(id int64) bool { f.ids = append(f.ids, id); return true }

var joinedAt = time.UnixMilli(1_700_000_000_000)

func lkEvent(id, typ, room, sid, identity string) *livekit.WebhookEvent {
	return &livekit.WebhookEvent{
		Event: typ, Id: id, CreatedAt: joinedAt.Add(30 * time.Second).Unix(),
		Room: &livekit.Room{Name: room},
		Participant: &livekit.ParticipantInfo{
			Sid: sid, Identity: identity, Name: "Rafa", JoinedAtMs: joinedAt.UnixMilli(),
		},
	}
}

// signedReq monta o POST que o LiveKit Cloud faria, assinado com apiKey/secret.
func signedReq(t *testing.T, apiKey, secret string, ev *livekit.WebhookEvent) *http.Request {
	t.Helper()
	body, err := protojson.Marshal(ev)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(body)
	jwt, err := auth.NewAccessToken(apiKey, secret).
		SetValidFor(5 * time.Minute).
		SetSha256(base64.StdEncoding.EncodeToString(sum[:])).
		ToJWT()
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/livekit/webhook", bytes.NewReader(body))
	req.Header.Set("Authorization", jwt)
	req.Header.Set("Content-Type", "application/webhook+json")
	return req
}

func serve(h http.Handler, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func rawCount(t *testing.T, st *store.Store) int {
	t.Helper()
	evs, err := st.ListUnprocessed(context.Background(), 100)
	if err != nil {
		t.Fatal(err)
	}
	return len(evs)
}

func TestWebhook_assinaturaInvalida(t *testing.T) {
	cfg, st, q := testCfg(), openStore(t), &fakeQ{}
	h := NewWebhookHandler(cfg, st, q, slog.Default(), nil)
	rec := serve(h, signedReq(t, cfg.APIKey, "outro-segredo-outro-segredo-123456", lkEvent("e1", "participant_joined", "sala", "PA_1", "Rafa-1")))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status %d, queria 401", rec.Code)
	}
	if rawCount(t, st) != 0 || len(q.ids) != 0 {
		t.Fatal("assinatura inválida não pode gravar nem enfileirar")
	}
}

func TestWebhook_semAssinatura(t *testing.T) {
	cfg, st, q := testCfg(), openStore(t), &fakeQ{}
	h := NewWebhookHandler(cfg, st, q, slog.Default(), nil)
	req := httptest.NewRequest(http.MethodPost, "/api/livekit/webhook", bytes.NewReader([]byte(`{"event":"participant_joined"}`)))
	if rec := serve(h, req); rec.Code != http.StatusUnauthorized {
		t.Fatalf("status %d, queria 401", rec.Code)
	}
}

func TestWebhook_joinedGravaEEnfileira(t *testing.T) {
	cfg, st, q := testCfg(), openStore(t), &fakeQ{}
	h := NewWebhookHandler(cfg, st, q, slog.Default(), nil)
	rec := serve(h, signedReq(t, cfg.APIKey, cfg.APISecret, lkEvent("evt-1", "participant_joined", "sala", "PA_1", "Rafa-1")))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	evs, _ := st.ListUnprocessed(context.Background(), 10)
	if len(evs) != 1 || len(q.ids) != 1 || q.ids[0] != evs[0].ID {
		t.Fatalf("linhas=%d enfileirados=%v", len(evs), q.ids)
	}
	e := evs[0]
	if e.Source != "livekit" || e.Type != "participant_joined" || e.Identity != "Rafa-1" ||
		e.ParticipantSID != "PA_1" || e.DedupKey != "lk:evt-1" {
		t.Fatalf("evento gravado: %+v", e)
	}
	if !e.OccurredAt.Equal(joinedAt.Add(30 * time.Second)) {
		t.Errorf("occurred_at = %v", e.OccurredAt)
	}
	var pl struct {
		Name     string `json:"name"`
		JoinedAt int64  `json:"joined_at"`
	}
	if err := json.Unmarshal(e.Payload, &pl); err != nil || pl.Name != "Rafa" || pl.JoinedAt != joinedAt.UnixMilli() {
		t.Fatalf("payload %s (%v)", e.Payload, err)
	}
}

func TestWebhook_reenvioNaoDuplica(t *testing.T) {
	cfg, st, q := testCfg(), openStore(t), &fakeQ{}
	h := NewWebhookHandler(cfg, st, q, slog.Default(), nil)
	for i := 0; i < 2; i++ {
		rec := serve(h, signedReq(t, cfg.APIKey, cfg.APISecret, lkEvent("evt-1", "participant_left", "sala", "PA_1", "Rafa-1")))
		if rec.Code != http.StatusOK {
			t.Fatalf("envio %d: status %d", i, rec.Code)
		}
	}
	if n := rawCount(t, st); n != 1 {
		t.Fatalf("linhas = %d, queria 1", n)
	}
	if len(q.ids) != 1 {
		t.Fatalf("Enqueue chamado %d vezes, queria 1", len(q.ids))
	}
}

func TestWebhook_outraSalaEIgnoradaComOk(t *testing.T) {
	cfg, st, q := testCfg(), openStore(t), &fakeQ{}
	h := NewWebhookHandler(cfg, st, q, slog.Default(), nil)
	rec := serve(h, signedReq(t, cfg.APIKey, cfg.APISecret, lkEvent("e", "participant_joined", "outra-sala", "PA_1", "x-1")))
	if rec.Code != http.StatusOK || rawCount(t, st) != 0 || len(q.ids) != 0 {
		t.Fatalf("status %d, linhas %d", rec.Code, rawCount(t, st))
	}
}

func TestWebhook_tipoIgnorado(t *testing.T) {
	cfg, st, q := testCfg(), openStore(t), &fakeQ{}
	h := NewWebhookHandler(cfg, st, q, slog.Default(), nil)
	for _, typ := range []string{"track_published", "room_started", "egress_ended"} {
		rec := serve(h, signedReq(t, cfg.APIKey, cfg.APISecret, lkEvent("e-"+typ, typ, "sala", "PA_1", "x-1")))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d", typ, rec.Code)
		}
	}
	if rawCount(t, st) != 0 {
		t.Fatal("tipos fora da lista não devem ser gravados")
	}
}

func TestWebhook_semParticipanteEIgnorado(t *testing.T) {
	cfg, st, q := testCfg(), openStore(t), &fakeQ{}
	h := NewWebhookHandler(cfg, st, q, slog.Default(), nil)
	ev := lkEvent("e", "participant_joined", "sala", "PA_1", "x-1")
	ev.Participant = nil
	rec := serve(h, signedReq(t, cfg.APIKey, cfg.APISecret, ev))
	if rec.Code != http.StatusOK || rawCount(t, st) != 0 {
		t.Fatalf("status %d, linhas %d", rec.Code, rawCount(t, st))
	}
}

func TestWebhook_metodoErrado(t *testing.T) {
	cfg, st := testCfg(), openStore(t)
	h := NewWebhookHandler(cfg, st, &fakeQ{}, slog.Default(), nil)
	rec := serve(h, httptest.NewRequest(http.MethodGet, "/api/livekit/webhook", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status %d, queria 405", rec.Code)
	}
}

func TestWebhook_corpoGrandeERecusado(t *testing.T) {
	cfg, st, q := testCfg(), openStore(t), &fakeQ{}
	h := NewWebhookHandler(cfg, st, q, slog.Default(), nil)
	req := httptest.NewRequest(http.MethodPost, "/api/livekit/webhook", bytes.NewReader(bytes.Repeat([]byte("x"), 200<<10)))
	req.Header.Set("Authorization", "qualquer")
	if rec := serve(h, req); rec.Code == http.StatusOK {
		t.Fatal("corpo gigante não deveria ser aceito")
	}
	if rawCount(t, st) != 0 {
		t.Fatal("nada deveria ser gravado")
	}
}
