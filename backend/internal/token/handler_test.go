package token

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/livekit/protocol/auth"

	"videocall/internal/config"
)

func testCfg() config.Config {
	return config.Config{
		LiveKitURL: "wss://x.livekit.cloud", APIKey: "devkey", APISecret: "secret-secret-secret-secret-1234",
		RoomName: "sala", RoomPassword: "segredo", Port: "8080",
	}
}

func post(h http.Handler, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/token", strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decode(t *testing.T, rec *httptest.ResponseRecorder) map[string]string {
	t.Helper()
	var m map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatalf("resposta não é JSON: %v (%s)", err, rec.Body.String())
	}
	return m
}

func TestToken_ok(t *testing.T) {
	cfg := testCfg()
	h := NewHandler(cfg)
	rec := post(h, `{"name":"Rafa","password":"segredo"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	m := decode(t, rec)
	if m["url"] != cfg.LiveKitURL {
		t.Errorf("url = %q", m["url"])
	}
	v, err := auth.ParseAPIToken(m["token"])
	if err != nil {
		t.Fatal(err)
	}
	std, claims, err := v.Verify(cfg.APISecret)
	if err != nil {
		t.Fatal(err)
	}
	g := claims.Video
	if g == nil || g.Room != cfg.RoomName || !g.RoomJoin {
		t.Fatalf("grant inesperado: %+v", g)
	}
	if g.CanPublish == nil || !*g.CanPublish || g.CanSubscribe == nil || !*g.CanSubscribe {
		t.Errorf("deveria poder publicar e assinar: %+v", g)
	}
	if !strings.HasPrefix(v.Identity(), "Rafa-") {
		t.Errorf("identidade = %q", v.Identity())
	}
	if claims.Name != "Rafa" {
		t.Errorf("name = %q", claims.Name)
	}
	want := time.Now().Add(6 * time.Hour)
	if got := std.ExpiresAt.Time; got.Before(want.Add(-time.Minute)) || got.After(want.Add(time.Minute)) {
		t.Errorf("expiração = %v, esperado perto de %v", got, want)
	}
}

func TestToken_wrongPassword(t *testing.T) {
	h := NewHandler(testCfg())
	rec := post(h, `{"name":"Rafa","password":"errada"}`)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status %d", rec.Code)
	}
	if _, ok := decode(t, rec)["token"]; ok {
		t.Error("não deveria devolver token")
	}
}

func TestToken_invalidName(t *testing.T) {
	h := NewHandler(testCfg())
	for _, name := range []string{"", "   ", strings.Repeat("a", 33)} {
		rec := post(h, `{"name":"`+name+`","password":"segredo"}`)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("nome %q: status %d, want 400", name, rec.Code)
		}
	}
	// 32 caracteres multibyte ainda é válido (conta runes, não bytes)
	rec := post(h, `{"name":"`+strings.Repeat("é", 32)+`","password":"segredo"}`)
	if rec.Code != http.StatusOK {
		t.Errorf("32 runes: status %d, want 200", rec.Code)
	}
}

func TestToken_sameNameDistinctIdentity(t *testing.T) {
	h := NewHandler(testCfg())
	ids := map[string]bool{}
	for i := 0; i < 2; i++ {
		m := decode(t, post(h, `{"name":"Rafa","password":"segredo"}`))
		v, err := auth.ParseAPIToken(m["token"])
		if err != nil {
			t.Fatal(err)
		}
		ids[v.Identity()] = true
	}
	if len(ids) != 2 {
		t.Errorf("identidades repetidas: %v", ids)
	}
}

func TestToken_badJSONAndMethod(t *testing.T) {
	h := NewHandler(testCfg())
	if rec := post(h, `{nope`); rec.Code != http.StatusBadRequest {
		t.Errorf("JSON inválido: status %d", rec.Code)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/token", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET: status %d", rec.Code)
	}
}
