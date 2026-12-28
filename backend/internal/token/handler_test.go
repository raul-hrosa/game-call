package token

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/livekit/protocol/auth"

	"videocall/internal/config"
	"videocall/internal/store"
)

func testCfg() config.Config {
	return config.Config{
		LiveKitURL: "wss://x.livekit.cloud", APIKey: "devkey", APISecret: "secret-secret-secret-secret-1234",
		Port: "8080",
	}
}

// fakeCounter responde sempre o mesmo número de pessoas (ou erro).
type fakeCounter struct {
	n   int
	err error
}

func (f fakeCounter) Count(context.Context, string) (int, error) { return f.n, f.err }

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

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

// newHandler monta o handler com a sala "sala" (senha "segredo", sem limite).
func newHandler(t *testing.T) http.Handler {
	t.Helper()
	return NewHandler(testCfg(), openStore(t), fakeCounter{}, quiet)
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
	h := NewHandler(cfg, openStore(t), fakeCounter{}, quiet)
	rec := post(h, `{"room":"sala","name":"Rafa","password":"segredo"}`)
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
	if g == nil || g.Room != "sala" || !g.RoomJoin {
		t.Fatalf("grant inesperado: %+v", g)
	}
	if g.CanPublish == nil || !*g.CanPublish || g.CanSubscribe == nil || !*g.CanSubscribe {
		t.Errorf("deveria poder publicar e assinar: %+v", g)
	}
	if g.CanUpdateOwnMetadata == nil || !*g.CanUpdateOwnMetadata {
		t.Errorf("deveria poder atualizar os próprios atributos (AFK): %+v", g)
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
	h := newHandler(t)
	rec := post(h, `{"room":"sala","name":"Rafa","password":"errada"}`)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status %d", rec.Code)
	}
	if _, ok := decode(t, rec)["token"]; ok {
		t.Error("não deveria devolver token")
	}
}

func TestToken_invalidName(t *testing.T) {
	h := newHandler(t)
	for _, name := range []string{"", "   ", strings.Repeat("a", 33)} {
		rec := post(h, `{"room":"sala","name":"`+name+`","password":"segredo"}`)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("nome %q: status %d, want 400", name, rec.Code)
		}
	}
	// 32 caracteres multibyte ainda é válido (conta runes, não bytes)
	rec := post(h, `{"room":"sala","name":"`+strings.Repeat("é", 32)+`","password":"segredo"}`)
	if rec.Code != http.StatusOK {
		t.Errorf("32 runes: status %d, want 200", rec.Code)
	}
}

func TestToken_sameNameDistinctIdentity(t *testing.T) {
	h := newHandler(t)
	ids := map[string]bool{}
	for i := 0; i < 2; i++ {
		m := decode(t, post(h, `{"room":"sala","name":"Rafa","password":"segredo"}`))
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
	h := newHandler(t)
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

func roomBody(room, password string) string {
	return `{"room":"` + room + `","name":"Rafa","password":"` + password + `"}`
}

func TestToken_salaInexistenteTemAMesmaRespostaQueSenhaErrada(t *testing.T) {
	h := newHandler(t)
	a, b := post(h, roomBody("nao-existe", "segredo")), post(h, roomBody("sala", "errada"))
	if a.Code != http.StatusUnauthorized || b.Code != http.StatusUnauthorized || a.Body.String() != b.Body.String() {
		t.Fatalf("sala inexistente (%d %s) deveria ser igual a senha errada (%d %s)", a.Code, a.Body, b.Code, b.Body)
	}
}

func TestToken_salaFechadaERecusada(t *testing.T) {
	st := openStore(t)
	closed := false
	if _, err := st.UpdateRoom(context.Background(), "sala", store.RoomUpdate{Open: &closed}); err != nil {
		t.Fatal(err)
	}
	h := NewHandler(testCfg(), st, fakeCounter{}, quiet)
	if rec := post(h, roomBody("sala", "segredo")); rec.Code != http.StatusForbidden {
		t.Fatalf("sala fechada: status %d", rec.Code)
	}
	// com a senha errada nem se descobre que está fechada
	if rec := post(h, roomBody("sala", "errada")); rec.Code != http.StatusUnauthorized {
		t.Fatalf("senha errada: status %d", rec.Code)
	}
}

func TestToken_limiteDeParticipantes(t *testing.T) {
	st := openStore(t)
	two := 2
	if _, err := st.UpdateRoom(context.Background(), "sala", store.RoomUpdate{MaxParticipants: &two}); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name    string
		counter fakeCounter
		want    int
	}{
		{"com vaga", fakeCounter{n: 1}, http.StatusOK},
		{"cheia", fakeCounter{n: 2}, http.StatusConflict},
		{"LiveKit fora do ar deixa entrar", fakeCounter{err: errors.New("fora")}, http.StatusOK},
	}
	for _, c := range cases {
		h := NewHandler(testCfg(), st, c.counter, quiet)
		if rec := post(h, roomBody("sala", "segredo")); rec.Code != c.want {
			t.Errorf("%s: status %d, want %d", c.name, rec.Code, c.want)
		}
	}
}
