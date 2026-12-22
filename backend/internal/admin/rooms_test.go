package admin

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"videocall/internal/store"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

type fakeEnder struct {
	ended []string
	err   error
}

func (f *fakeEnder) End(_ context.Context, room string) error {
	f.ended = append(f.ended, room)
	return f.err
}

// roomsMux monta as rotas de sala como o main as monta, atrás do RequireAdmin.
func roomsMux(t *testing.T, st *store.Store, e Ender) (http.Handler, string) {
	t.Helper()
	cfg := testCfg()
	mux := http.NewServeMux()
	mux.Handle("/api/admin/rooms", RequireAdmin(cfg, NewRoomsHandler(st, quiet)))
	mux.Handle("/api/admin/rooms/{slug}", RequireAdmin(cfg, NewRoomHandler(st, e, quiet)))
	mux.Handle("/api/admin/rooms/{slug}/end", RequireAdmin(cfg, NewRoomEndHandler(st, e, quiet)))
	mux.Handle("/api/rooms/{slug}", NewPublicRoomHandler(st, quiet))
	return mux, login(t, cfg)
}

func TestRooms_exigemAdmin(t *testing.T) {
	h, _ := roomsMux(t, openStore(t), &fakeEnder{})
	for _, c := range [][2]string{
		{"GET", "/api/admin/rooms"}, {"POST", "/api/admin/rooms"},
		{"PATCH", "/api/admin/rooms/sala"}, {"DELETE", "/api/admin/rooms/sala"}, {"POST", "/api/admin/rooms/sala/end"},
	} {
		if rec := do(h, c[0], c[1], "", `{}`); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s sem token: status %d", c[0], c[1], rec.Code)
		}
	}
}

func TestRooms_criarEListar(t *testing.T) {
	st := openStore(t)
	h, tok := roomsMux(t, st, &fakeEnder{})

	rec := do(h, "POST", "/api/admin/rooms", tok, `{"name":"  Jogatina ","password":"segredo","max_participants":6}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("criar: status %d: %s", rec.Code, rec.Body)
	}
	var created roomJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if len(created.Slug) != 10 || created.Name != "Jogatina" || created.MaxParticipants != 6 || !created.Open {
		t.Fatalf("sala criada: %+v", created)
	}
	if strings.Contains(rec.Body.String(), "segredo") || strings.Contains(rec.Body.String(), "$2a$") {
		t.Error("a resposta não pode conter a senha nem o hash")
	}
	room, err := st.GetRoom(context.Background(), created.Slug)
	if err != nil || !room.CheckPassword("segredo") {
		t.Fatalf("a sala não foi gravada com a senha: err=%v", err)
	}

	rec = do(h, "GET", "/api/admin/rooms", tok, "")
	var list struct{ Rooms []roomJSON }
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &list) != nil || len(list.Rooms) != 2 /* a "sala" do openStore + a criada */ {
		t.Fatalf("listar: status %d: %s", rec.Code, rec.Body)
	}
}

func TestRooms_criarComEnderecoPropriooEValidacoes(t *testing.T) {
	h, tok := roomsMux(t, openStore(t), &fakeEnder{})
	if rec := do(h, "POST", "/api/admin/rooms", tok, `{"slug":"minha-sala","name":"A","password":"segredo"}`); rec.Code != http.StatusCreated {
		t.Fatalf("slug próprio: status %d: %s", rec.Code, rec.Body)
	}
	if rec := do(h, "POST", "/api/admin/rooms", tok, `{"slug":"minha-sala","name":"B","password":"segredo"}`); rec.Code != http.StatusConflict {
		t.Errorf("slug repetido: status %d", rec.Code)
	}
	bad := map[string]string{
		"sem nome":           `{"name":"  ","password":"segredo"}`,
		"nome longo":         `{"name":"` + strings.Repeat("a", 41) + `","password":"segredo"}`,
		"senha curta":        `{"name":"A","password":"abc"}`,
		"senha longa":        `{"name":"A","password":"` + strings.Repeat("a", 73) + `"}`,
		"limite negativo":    `{"name":"A","password":"segredo","max_participants":-1}`,
		"slug com maiúscula": `{"slug":"Minha","name":"A","password":"segredo"}`,
		"slug com barra":     `{"slug":"a/b/c","name":"A","password":"segredo"}`,
		"json ruim":          `{nope`,
	}
	for name, body := range bad {
		if rec := do(h, "POST", "/api/admin/rooms", tok, body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", name, rec.Code)
		}
	}
}

func TestRooms_editarFecharEApagar(t *testing.T) {
	st := openStore(t) // já tem a sala "sala"
	e := &fakeEnder{}
	h, tok := roomsMux(t, st, e)

	rec := do(h, "PATCH", "/api/admin/rooms/sala", tok, `{"open":false,"max_participants":3,"name":"Nova","password":"novasenha"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("editar: status %d: %s", rec.Code, rec.Body)
	}
	room, _ := st.GetRoom(context.Background(), "sala")
	if room.Open || room.MaxParticipants != 3 || room.Name != "Nova" || !room.CheckPassword("novasenha") {
		t.Fatalf("sala depois de editar: %+v", room)
	}
	if rec := do(h, "PATCH", "/api/admin/rooms/sala", tok, `{"password":"x"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("senha curta: status %d", rec.Code)
	}
	if rec := do(h, "PATCH", "/api/admin/rooms/nao-existe", tok, `{"open":true}`); rec.Code != http.StatusNotFound {
		t.Errorf("sala inexistente: status %d", rec.Code)
	}

	if rec := do(h, "DELETE", "/api/admin/rooms/sala", tok, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("apagar: status %d: %s", rec.Code, rec.Body)
	}
	if ok, _ := st.RoomExists(context.Background(), "sala"); ok {
		t.Error("a sala não foi apagada")
	}
	if len(e.ended) != 1 || e.ended[0] != "sala" {
		t.Errorf("apagar deveria derrubar quem está na sala no LiveKit: %v", e.ended)
	}
	if rec := do(h, "DELETE", "/api/admin/rooms/sala", tok, ""); rec.Code != http.StatusNotFound {
		t.Errorf("apagar de novo: status %d", rec.Code)
	}
}

func TestRooms_encerrarFechaEDerruba(t *testing.T) {
	st := openStore(t)
	e := &fakeEnder{}
	h, tok := roomsMux(t, st, e)

	if rec := do(h, "POST", "/api/admin/rooms/sala/end", tok, ""); rec.Code != http.StatusOK {
		t.Fatalf("encerrar: status %d: %s", rec.Code, rec.Body)
	}
	room, _ := st.GetRoom(context.Background(), "sala")
	if room.Open {
		t.Error("encerrar deveria fechar a sala para novas entradas")
	}
	if len(e.ended) != 1 || e.ended[0] != "sala" {
		t.Errorf("deveria derrubar a sala no LiveKit: %v", e.ended)
	}

	e.err = errors.New("livekit fora")
	if rec := do(h, "POST", "/api/admin/rooms/sala/end", tok, ""); rec.Code != http.StatusBadGateway {
		t.Errorf("LiveKit falhou: status %d, want 502", rec.Code)
	}
	if rec := do(h, "POST", "/api/admin/rooms/nao-existe/end", tok, ""); rec.Code != http.StatusNotFound {
		t.Errorf("sala inexistente: status %d", rec.Code)
	}
	if rec := do(h, "GET", "/api/admin/rooms/sala/end", tok, ""); rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET: status %d", rec.Code)
	}
}

func TestRooms_publicoDaONomeSemSegredos(t *testing.T) {
	h, _ := roomsMux(t, openStore(t), &fakeEnder{})
	rec := do(h, "GET", "/api/rooms/sala", "", "")
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "hash") || strings.Contains(rec.Body.String(), "segredo") {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out["name"] != "Sala" || out["open"] != true || len(out) != 2 {
		t.Errorf("corpo: %v", out)
	}
	if rec := do(h, "GET", "/api/rooms/nao-existe", "", ""); rec.Code != http.StatusNotFound {
		t.Errorf("sala inexistente: status %d", rec.Code)
	}
}
