package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/livekit/protocol/auth"

	"videocall/internal/config"
	"videocall/internal/store"
)

const adminSecret = "0123456789abcdef0123456789abcdef"

func testCfg() config.Config {
	return config.Config{
		APIKey: "devkey", APISecret: "secret-secret-secret-secret-1234", RoomName: "sala",
		AdminPassword: "senha-admin", AdminJWTSecret: adminSecret,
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

func do(h http.Handler, method, target, bearer, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func login(t *testing.T, cfg config.Config) string {
	t.Helper()
	rec := do(NewLoginHandler(cfg, nil), http.MethodPost, "/api/admin/login", "", `{"password":"senha-admin"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("login: status %d: %s", rec.Code, rec.Body.String())
	}
	var out struct{ Token string }
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.Token == "" {
		t.Fatalf("login sem token: %s", rec.Body.String())
	}
	return out.Token
}

func TestLogin_senhaErrada(t *testing.T) {
	rec := do(NewLoginHandler(testCfg(), nil), http.MethodPost, "/api/admin/login", "", `{"password":"errada"}`)
	if rec.Code != http.StatusUnauthorized || strings.Contains(rec.Body.String(), "token") {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
}

func TestLogin_entradasRuins(t *testing.T) {
	h := NewLoginHandler(testCfg(), nil)
	if rec := do(h, http.MethodPost, "/x", "", `{nope`); rec.Code != http.StatusBadRequest {
		t.Errorf("JSON ruim: status %d", rec.Code)
	}
	if rec := do(h, http.MethodGet, "/x", "", ``); rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET: status %d", rec.Code)
	}
}

func TestLogin_tokenPassaNoRequireAdmin(t *testing.T) {
	cfg := testCfg()
	h := RequireAdmin(cfg, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	if rec := do(h, http.MethodGet, "/x", login(t, cfg), ""); rec.Code != http.StatusNoContent {
		t.Fatalf("status %d", rec.Code)
	}
}

func TestRequireAdmin_recusaCredenciaisErradas(t *testing.T) {
	cfg := testCfg()
	h := RequireAdmin(cfg, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	sign := func(method jwt.SigningMethod, claims jwt.MapClaims, key any) string {
		s, err := jwt.NewWithClaims(method, claims).SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	future := time.Now().Add(time.Hour).Unix()
	roomJWT, err := auth.NewAccessToken(cfg.APIKey, cfg.APISecret).
		SetVideoGrant(&auth.VideoGrant{RoomJoin: true, Room: cfg.RoomName}).SetIdentity("Rafa-1").ToJWT()
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"sem token":          "",
		"lixo":               "nao-e-jwt",
		"expirado":           sign(jwt.SigningMethodHS256, jwt.MapClaims{"role": "admin", "exp": time.Now().Add(-time.Minute).Unix()}, []byte(adminSecret)),
		"outro segredo":      sign(jwt.SigningMethodHS256, jwt.MapClaims{"role": "admin", "exp": future}, []byte("ffffffffffffffffffffffffffffffff")),
		"sem papel de admin": sign(jwt.SigningMethodHS256, jwt.MapClaims{"role": "user", "exp": future}, []byte(adminSecret)),
		"sem exp":            sign(jwt.SigningMethodHS256, jwt.MapClaims{"role": "admin"}, []byte(adminSecret)),
		"alg none":           sign(jwt.SigningMethodNone, jwt.MapClaims{"role": "admin", "exp": future}, jwt.UnsafeAllowNoneSignatureType),
		"token da sala":      roomJWT,
	}
	for name, tok := range cases {
		if rec := do(h, http.MethodGet, "/x", tok, ""); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s: status %d, queria 401", name, rec.Code)
		}
	}
	// e um token válido do mesmo helper passa (o helper só difere nos campos acima)
	ok := sign(jwt.SigningMethodHS256, jwt.MapClaims{"role": "admin", "exp": future}, []byte(adminSecret))
	if rec := do(h, http.MethodGet, "/x", ok, ""); rec.Code != http.StatusNoContent {
		t.Errorf("token válido montado à mão: status %d", rec.Code)
	}
}

func seed(t *testing.T, st *store.Store, n int) []int64 {
	t.Helper()
	ids := make([]int64, 0, n)
	base := time.UnixMilli(1_700_000_000_000)
	for i := 0; i < n; i++ {
		var id int64
		err := st.InTx(context.Background(), func(tx *store.Tx) error {
			var err error
			id, err = tx.UpsertJoin(context.Background(), store.Join{
				SID: fmt.Sprintf("PA_%d", i), Identity: fmt.Sprintf("p%d-x", i), Name: fmt.Sprintf("p%d", i),
				JoinedAt: base.Add(time.Duration(i) * time.Minute),
			})
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	return ids
}

type sessionsResp struct {
	Sessions []struct {
		ID          int64  `json:"id"`
		Name        string `json:"name"`
		Identity    string `json:"identity"`
		JoinedAt    int64  `json:"joined_at"`
		LeftAt      *int64 `json:"left_at"`
		EndReason   string `json:"end_reason"`
		Reconnects  int    `json:"reconnects"`
		MediaErrors int    `json:"media_errors"`
	} `json:"sessions"`
	NextBefore *int64 `json:"next_before"`
}

func getSessions(t *testing.T, h http.Handler, query string) (sessionsResp, int) {
	t.Helper()
	rec := do(h, http.MethodGet, "/api/admin/sessions"+query, "", "")
	var out sessionsResp
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("resposta não é JSON: %v (%s)", err, rec.Body.String())
		}
	}
	return out, rec.Code
}

func TestSessions_paginacao(t *testing.T) {
	st := openStore(t)
	ids := seed(t, st, 5)
	h := NewSessionsHandler(st)

	p1, code := getSessions(t, h, "?limit=2")
	if code != http.StatusOK || len(p1.Sessions) != 2 || p1.Sessions[0].ID != ids[4] || p1.Sessions[1].ID != ids[3] {
		t.Fatalf("página 1: code=%d %+v", code, p1)
	}
	if p1.NextBefore == nil || *p1.NextBefore != ids[3] {
		t.Fatalf("next_before = %v, queria %d", p1.NextBefore, ids[3])
	}
	if p1.Sessions[0].Name != "p4" || p1.Sessions[0].LeftAt != nil || p1.Sessions[0].JoinedAt == 0 {
		t.Fatalf("campos da sessão: %+v", p1.Sessions[0])
	}
	p2, _ := getSessions(t, h, fmt.Sprintf("?limit=2&before=%d", *p1.NextBefore))
	if len(p2.Sessions) != 2 || p2.Sessions[0].ID != ids[2] || p2.NextBefore == nil {
		t.Fatalf("página 2: %+v", p2)
	}
	p3, _ := getSessions(t, h, fmt.Sprintf("?limit=2&before=%d", *p2.NextBefore))
	if len(p3.Sessions) != 1 || p3.Sessions[0].ID != ids[0] || p3.NextBefore != nil {
		t.Fatalf("última página: %+v", p3)
	}
}

func TestSessions_padraoDeLimite(t *testing.T) {
	st := openStore(t)
	seed(t, st, 3)
	out, code := getSessions(t, NewSessionsHandler(st), "")
	if code != http.StatusOK || len(out.Sessions) != 3 || out.NextBefore != nil {
		t.Fatalf("code=%d %+v", code, out)
	}
}

func TestSessions_parametrosInvalidos(t *testing.T) {
	h := NewSessionsHandler(openStore(t))
	for _, q := range []string{"?limit=abc", "?limit=0", "?limit=-1", "?limit=201", "?before=x", "?before=-3"} {
		if _, code := getSessions(t, h, q); code != http.StatusBadRequest {
			t.Errorf("%s: status %d, queria 400", q, code)
		}
	}
	if rec := do(h, http.MethodPost, "/api/admin/sessions", "", ""); rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST: status %d", rec.Code)
	}
}

func eventsMux(st *store.Store) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /api/admin/sessions/{id}/events", NewSessionEventsHandler(st))
	return mux
}

func TestSessionEvents_ok(t *testing.T) {
	st := openStore(t)
	ids := seed(t, st, 1)
	at := time.UnixMilli(1_700_000_005_000)
	st.InTx(context.Background(), func(tx *store.Tx) error {
		return tx.InsertSessionEvent(context.Background(), store.SessionEvent{
			SessionID: &ids[0], Type: "media_error", OccurredAt: at, Detail: []byte(`{"kind":"camera","reason":"permission"}`)})
	})
	rec := do(eventsMux(st), http.MethodGet, fmt.Sprintf("/api/admin/sessions/%d/events", ids[0]), "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Events []struct {
			Type   string          `json:"type"`
			At     int64           `json:"at"`
			Detail json.RawMessage `json:"detail"`
		} `json:"events"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || len(out.Events) != 1 {
		t.Fatalf("resposta: %s (%v)", rec.Body.String(), err)
	}
	e := out.Events[0]
	if e.Type != "media_error" || e.At != at.UnixMilli() || string(e.Detail) != `{"kind":"camera","reason":"permission"}` {
		t.Fatalf("evento: %+v (%s)", e, e.Detail)
	}
}

func TestSessionEvents_idInvalidoEDesconhecido(t *testing.T) {
	h := eventsMux(openStore(t))
	for _, id := range []string{"abc", "0", "-1"} {
		if rec := do(h, http.MethodGet, "/api/admin/sessions/"+id+"/events", "", ""); rec.Code != http.StatusBadRequest {
			t.Errorf("id %q: status %d, queria 400", id, rec.Code)
		}
	}
	rec := do(h, http.MethodGet, "/api/admin/sessions/999/events", "", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"events":[]`) {
		t.Errorf("sessão sem eventos: status %d body %s", rec.Code, rec.Body.String())
	}
}
