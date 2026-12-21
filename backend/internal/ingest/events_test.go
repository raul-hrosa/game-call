package ingest

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/livekit/protocol/auth"
)

func roomToken(t *testing.T, room, identity string, valid time.Duration, secret string) string {
	t.Helper()
	tok, err := auth.NewAccessToken("devkey", secret).
		SetVideoGrant(&auth.VideoGrant{RoomJoin: true, Room: room}).
		SetIdentity(identity).SetValidFor(valid).ToJWT()
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

// handSignedToken assina um token de sala à mão, para controlar a validade: o
// AccessToken do LiveKit troca durações <= 0 pelo padrão.
func handSignedToken(t *testing.T, room, identity, secret string, exp time.Time) string {
	t.Helper()
	tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"iss": "devkey", "sub": identity, "nbf": time.Now().Add(-2 * time.Hour).Unix(),
		"exp": exp.Unix(),
		"video": map[string]any{"room": room, "roomJoin": true},
	}).SignedString([]byte(secret))
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func postEvents(h http.Handler, bearer, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/events", strings.NewReader(body))
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func evJSON(id, typ string, at int64, detail string) string {
	return fmt.Sprintf(`{"id":%q,"type":%q,"at":%d,"detail":%s}`, id, typ, at, detail)
}

func batch(evs ...string) string { return `{"events":[` + strings.Join(evs, ",") + `]}` }

func nowMs() int64 { return time.Now().UnixMilli() }

func TestEvents_semToken(t *testing.T) {
	h := NewEventsHandler(testCfg(), openStore(t), &fakeQ{}, slog.Default(), nil)
	if rec := postEvents(h, "", batch(evJSON("1", "reconnected", nowMs(), `{}`))); rec.Code != http.StatusUnauthorized {
		t.Fatalf("status %d, queria 401", rec.Code)
	}
}

func TestEvents_tokenInvalidoExpiradoEDeOutroSegredo(t *testing.T) {
	cfg := testCfg()
	h := NewEventsHandler(cfg, openStore(t), &fakeQ{}, slog.Default(), nil)
	body := batch(evJSON("1", "reconnected", nowMs(), `{}`))
	cases := map[string]string{
		"lixo":            "isto-nao-e-um-jwt",
		"expirado":        handSignedToken(t, cfg.RoomName, "Rafa-1", cfg.APISecret, time.Now().Add(-time.Hour)),
		"outro segredo":   roomToken(t, cfg.RoomName, "Rafa-1", time.Hour, "outro-segredo-outro-segredo-123456"),
	}
	for name, tok := range cases {
		if rec := postEvents(h, tok, body); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s: status %d, queria 401", name, rec.Code)
		}
	}
}

func TestEvents_tokenAssinadoAMaoComValidadeFuturaPassa(t *testing.T) {
	cfg := testCfg()
	h := NewEventsHandler(cfg, openStore(t), &fakeQ{}, slog.Default(), nil)
	tok := handSignedToken(t, cfg.RoomName, "Rafa-1", cfg.APISecret, time.Now().Add(time.Hour))
	if rec := postEvents(h, tok, batch(evJSON("1", "reconnected", nowMs(), `{}`))); rec.Code != http.StatusAccepted {
		t.Fatalf("status %d, queria 202 (o helper só difere no exp)", rec.Code)
	}
}

func TestEvents_tokenDeAdminNaoServe(t *testing.T) {
	cfg := testCfg()
	h := NewEventsHandler(cfg, openStore(t), &fakeQ{}, slog.Default(), nil)
	adm, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"role": "admin", "exp": time.Now().Add(time.Hour).Unix(),
	}).SignedString([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	if rec := postEvents(h, adm, batch(evJSON("1", "reconnected", nowMs(), `{}`))); rec.Code != http.StatusUnauthorized {
		t.Fatalf("status %d, queria 401", rec.Code)
	}
}

func TestEvents_tokenDeOutraSala(t *testing.T) {
	cfg := testCfg()
	h := NewEventsHandler(cfg, openStore(t), &fakeQ{}, slog.Default(), nil)
	tok := roomToken(t, "outra-sala", "Rafa-1", time.Hour, cfg.APISecret)
	if rec := postEvents(h, tok, batch(evJSON("1", "reconnected", nowMs(), `{}`))); rec.Code != http.StatusForbidden {
		t.Fatalf("status %d, queria 403", rec.Code)
	}
}

func TestEvents_validacoesDoCorpo(t *testing.T) {
	cfg := testCfg()
	st := openStore(t)
	h := NewEventsHandler(cfg, st, &fakeQ{}, slog.Default(), nil)
	tok := roomToken(t, cfg.RoomName, "Rafa-1", time.Hour, cfg.APISecret)
	big := `{"x":"` + strings.Repeat("a", 600) + `"}`
	var many []string
	for i := 0; i < 21; i++ {
		many = append(many, evJSON(fmt.Sprint("m", i), "reconnected", nowMs(), `{}`))
	}
	cases := map[string]string{
		"tipo desconhecido": batch(evJSON("1", "hackear", nowMs(), `{}`)),
		"lote com 21":       batch(many...),
		"detail grande":     batch(evJSON("1", "media_error", nowMs(), big)),
		"sem id":            batch(evJSON("", "reconnected", nowMs(), `{}`)),
		"lote vazio":        `{"events":[]}`,
		"json quebrado":     `{nope`,
		"detail não objeto": batch(evJSON("1", "media_error", nowMs(), `"texto"`)),
		"um bom e um ruim":  batch(evJSON("ok", "reconnected", nowMs(), `{}`), evJSON("ruim", "hackear", nowMs(), `{}`)),
	}
	for name, body := range cases {
		if rec := postEvents(h, tok, body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d, queria 400", name, rec.Code)
		}
	}
	if n := rawCount(t, st); n != 0 {
		t.Fatalf("lote inválido não pode gravar nada, mas há %d linhas", n)
	}
}

func TestEvents_ok(t *testing.T) {
	cfg, st, q := testCfg(), openStore(t), &fakeQ{}
	h := NewEventsHandler(cfg, st, q, slog.Default(), nil)
	tok := roomToken(t, cfg.RoomName, "Rafa-ab12", time.Hour, cfg.APISecret)
	at := nowMs() - 1000
	rec := postEvents(h, tok, batch(
		evJSON("e1", "media_error", at, `{"kind":"camera","reason":"permission"}`),
		evJSON("e2", "device_changed", at+1, `{"kind":"audioinput"}`),
	))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	evs, _ := st.ListUnprocessed(context.Background(), 10)
	if len(evs) != 2 || len(q.ids) != 2 {
		t.Fatalf("linhas=%d enfileirados=%v", len(evs), q.ids)
	}
	e := evs[0]
	if e.Source != "browser" || e.Identity != "Rafa-ab12" || e.Type != "media_error" ||
		e.DedupKey != "b:Rafa-ab12:e1" || e.OccurredAt.UnixMilli() != at ||
		string(e.Payload) != `{"kind":"camera","reason":"permission"}` {
		t.Fatalf("evento gravado: %+v (payload %s)", e, e.Payload)
	}
}

func TestEvents_identidadeVemDoTokenNaoDoCorpo(t *testing.T) {
	cfg, st := testCfg(), openStore(t)
	h := NewEventsHandler(cfg, st, &fakeQ{}, slog.Default(), nil)
	tok := roomToken(t, cfg.RoomName, "Rafa-ab12", time.Hour, cfg.APISecret)
	body := `{"events":[{"id":"1","type":"reconnected","at":1,"identity":"Outro-ff","detail":{}}]}`
	if rec := postEvents(h, tok, body); rec.Code != http.StatusAccepted {
		t.Fatalf("status %d", rec.Code)
	}
	evs, _ := st.ListUnprocessed(context.Background(), 10)
	if len(evs) != 1 || evs[0].Identity != "Rafa-ab12" {
		t.Fatalf("identidade gravada: %+v", evs)
	}
}

func TestEvents_reenvioNaoDuplica(t *testing.T) {
	cfg, st, q := testCfg(), openStore(t), &fakeQ{}
	h := NewEventsHandler(cfg, st, q, slog.Default(), nil)
	tok := roomToken(t, cfg.RoomName, "Rafa-1", time.Hour, cfg.APISecret)
	body := batch(evJSON("e1", "reconnected", nowMs(), `{}`))
	for i := 0; i < 2; i++ {
		if rec := postEvents(h, tok, body); rec.Code != http.StatusAccepted {
			t.Fatalf("envio %d: status %d", i, rec.Code)
		}
	}
	if rawCount(t, st) != 1 || len(q.ids) != 1 {
		t.Fatalf("linhas=%d enfileirados=%d, queria 1 e 1", rawCount(t, st), len(q.ids))
	}
}

func TestEvents_relogioMalucoUsaHoraDoServidor(t *testing.T) {
	cfg, st := testCfg(), openStore(t)
	h := NewEventsHandler(cfg, st, &fakeQ{}, slog.Default(), nil)
	tok := roomToken(t, cfg.RoomName, "Rafa-1", time.Hour, cfg.APISecret)
	before := time.Now()
	postEvents(h, tok, batch(evJSON("e1", "reconnected", 5, `{}`)))
	evs, _ := st.ListUnprocessed(context.Background(), 10)
	if len(evs) != 1 || evs[0].OccurredAt.Before(before.Add(-time.Second)) {
		t.Fatalf("occurred_at deveria ser a hora do servidor: %+v", evs)
	}
}

func TestEvents_limitePorIdentidade(t *testing.T) {
	cfg, st := testCfg(), openStore(t)
	h := NewEventsHandler(cfg, st, &fakeQ{}, slog.Default(), nil)
	rafa := roomToken(t, cfg.RoomName, "Rafa-1", time.Hour, cfg.APISecret)
	ana := roomToken(t, cfg.RoomName, "Ana-1", time.Hour, cfg.APISecret)
	// O limitador é um balde de 120 fichas que reabastece 2 por segundo. Em vez de
	// supor que 121 requisições cabem antes de qualquer reabastecimento (depende
	// da velocidade da máquina), conta quantas passaram e compara com o teto
	// que o tempo decorrido permite.
	const sent = 160
	start := time.Now()
	accepted, limited := 0, 0
	for i := 0; i < sent; i++ {
		switch postEvents(h, rafa, batch(evJSON(fmt.Sprint("e", i), "reconnected", nowMs(), `{}`))).Code {
		case http.StatusAccepted:
			accepted++
		case http.StatusTooManyRequests:
			limited++
		default:
			t.Fatalf("status inesperado na requisição %d", i)
		}
	}
	ceiling := 120 + int(time.Since(start).Seconds()*2) + 1
	if accepted > ceiling || limited == 0 || accepted+limited != sent {
		t.Fatalf("aceitas=%d (teto %d), limitadas=%d de %d", accepted, ceiling, limited, sent)
	}
	if rec := postEvents(h, ana, batch(evJSON("a1", "reconnected", nowMs(), `{}`))); rec.Code != http.StatusAccepted {
		t.Fatalf("outra identidade: status %d, queria 202", rec.Code)
	}
}

func TestEvents_metodoErrado(t *testing.T) {
	h := NewEventsHandler(testCfg(), openStore(t), &fakeQ{}, slog.Default(), nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/events", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status %d, queria 405", rec.Code)
	}
}
