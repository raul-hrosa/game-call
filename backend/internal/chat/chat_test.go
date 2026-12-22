package chat

import (
	"context"
	"encoding/json"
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

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

func testCfg() config.Config {
	return config.Config{APIKey: "devkey", APISecret: "secret-secret-secret-secret-1234"}
}

func setup(t *testing.T) (http.Handler, *store.Store) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	for _, slug := range []string{"sala", "outra"} {
		if _, err := st.CreateRoom(context.Background(), slug, slug, "segredo", 0); err != nil {
			t.Fatal(err)
		}
	}
	return NewHandler(testCfg(), st, quiet), st
}

func token(t *testing.T, room, identity, name string) string {
	t.Helper()
	cfg := testCfg()
	tok, err := auth.NewAccessToken(cfg.APIKey, cfg.APISecret).
		SetVideoGrant(&auth.VideoGrant{RoomJoin: true, Room: room}).
		SetIdentity(identity).SetName(name).SetValidFor(time.Hour).ToJWT()
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func do(h http.Handler, method, target, bearer, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func history(t *testing.T, h http.Handler, tok string) []messageJSON {
	t.Helper()
	rec := do(h, "GET", "/api/chat", tok, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET: status %d: %s", rec.Code, rec.Body)
	}
	var out struct{ Messages []messageJSON }
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out.Messages
}

func TestChat_enviarELer(t *testing.T) {
	h, _ := setup(t)
	ana, beto := token(t, "sala", "Ana-1", "Ana"), token(t, "sala", "Beto-2", "Beto")
	if rec := do(h, "POST", "/api/chat", ana, `{"id":"m1","message":"  Oi, pessoal!  "}`); rec.Code != http.StatusNoContent {
		t.Fatalf("POST: status %d: %s", rec.Code, rec.Body)
	}
	if rec := do(h, "POST", "/api/chat", beto, `{"id":"m2","message":"Oi, Ana!"}`); rec.Code != http.StatusNoContent {
		t.Fatalf("POST: status %d", rec.Code)
	}
	// quem entra depois lê a conversa toda, em ordem, com o nome vindo do token
	got := history(t, h, token(t, "sala", "Caio-3", "Caio"))
	if len(got) != 2 || got[0].Message != "Oi, pessoal!" || got[0].Name != "Ana" || got[0].Identity != "Ana-1" || got[1].Name != "Beto" {
		t.Fatalf("histórico: %+v", got)
	}
	if got[0].ID != "m1" || got[0].At == 0 {
		t.Errorf("faltou id ou hora: %+v", got[0])
	}
}

func TestChat_cadaSalaVeSoAsSuas(t *testing.T) {
	h, _ := setup(t)
	do(h, "POST", "/api/chat", token(t, "sala", "Ana-1", "Ana"), `{"id":"m1","message":"segredo da sala"}`)
	if got := history(t, h, token(t, "outra", "Bia-1", "Bia")); len(got) != 0 {
		t.Fatalf("outra sala não pode ver: %+v", got)
	}
}

func TestChat_reenvioNaoDuplica(t *testing.T) {
	h, _ := setup(t)
	ana := token(t, "sala", "Ana-1", "Ana")
	for i := 0; i < 2; i++ {
		do(h, "POST", "/api/chat", ana, `{"id":"m1","message":"oi"}`)
	}
	if got := history(t, h, ana); len(got) != 1 {
		t.Fatalf("mensagem duplicada: %+v", got)
	}
}

func TestChat_semTokenOuTokenDeSalaApagada(t *testing.T) {
	h, st := setup(t)
	if rec := do(h, "GET", "/api/chat", "", ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("sem token: status %d", rec.Code)
	}
	if rec := do(h, "POST", "/api/chat", "lixo", `{"id":"a","message":"x"}`); rec.Code != http.StatusUnauthorized {
		t.Errorf("token ruim: status %d", rec.Code)
	}
	tok := token(t, "sala", "Ana-1", "Ana")
	if err := st.DeleteRoom(context.Background(), "sala"); err != nil {
		t.Fatal(err)
	}
	if rec := do(h, "GET", "/api/chat", tok, ""); rec.Code != http.StatusForbidden {
		t.Errorf("sala apagada: status %d", rec.Code)
	}
}

func TestChat_validacoes(t *testing.T) {
	h, _ := setup(t)
	ana := token(t, "sala", "Ana-1", "Ana")
	bad := map[string]string{
		"sem id":      `{"message":"oi"}`,
		"id longo":    `{"id":"` + strings.Repeat("a", 65) + `","message":"oi"}`,
		"vazia":       `{"id":"a","message":"   "}`,
		"muito longa": `{"id":"a","message":"` + strings.Repeat("é", 2001) + `"}`,
		"json ruim":   `{nope`,
	}
	for name, body := range bad {
		if rec := do(h, "POST", "/api/chat", ana, body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", name, rec.Code)
		}
	}
	if rec := do(h, "POST", "/api/chat", ana, `{"id":"a","message":"`+strings.Repeat("é", 2000)+`"}`); rec.Code != http.StatusNoContent {
		t.Errorf("2000 caracteres deveria passar: status %d", rec.Code)
	}
	if rec := do(h, "GET", "/api/chat?limit=0", ana, ""); rec.Code != http.StatusBadRequest {
		t.Errorf("limit 0: status %d", rec.Code)
	}
	if rec := do(h, "DELETE", "/api/chat", ana, ""); rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("DELETE: status %d", rec.Code)
	}
}

func TestChat_limiteDeEnvios(t *testing.T) {
	h, _ := setup(t)
	ana := token(t, "sala", "Ana-1", "Ana")
	var last int
	for i := 0; i < postsPerMinute+5; i++ {
		last = do(h, "POST", "/api/chat", ana, `{"id":"m`+strings.Repeat("x", i%5)+string(rune('a'+i%26))+`","message":"oi"}`).Code
	}
	if last != http.StatusTooManyRequests {
		t.Errorf("depois do limite deveria dar 429, deu %d", last)
	}
}
