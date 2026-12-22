package reconcile

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/livekit/protocol/livekit"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

const listPath = "/twirp/livekit.RoomService/ListParticipants"

// readRoom lê a sala pedida, em protobuf ou JSON (o cliente do SDK escolhe).
func readRoom(t *testing.T, r *http.Request) string {
	t.Helper()
	body, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatal(err)
	}
	var req livekit.ListParticipantsRequest
	if strings.Contains(r.Header.Get("Content-Type"), "json") {
		err = protojson.Unmarshal(body, &req)
	} else {
		err = proto.Unmarshal(body, &req)
	}
	if err != nil {
		t.Fatalf("pedido ilegível: %v", err)
	}
	return req.Room
}

// writeList responde com a lista, no mesmo formato do pedido.
func writeList(t *testing.T, w http.ResponseWriter, r *http.Request, ids ...string) {
	t.Helper()
	resp := &livekit.ListParticipantsResponse{}
	for _, id := range ids {
		resp.Participants = append(resp.Participants, &livekit.ParticipantInfo{Identity: id})
	}
	var (
		out []byte
		err error
		ct  = "application/protobuf"
	)
	if strings.Contains(r.Header.Get("Content-Type"), "json") {
		ct = "application/json"
		out, err = protojson.Marshal(resp)
	} else {
		out, err = proto.Marshal(resp)
	}
	if err != nil {
		t.Fatal(err)
	}
	w.Header().Set("Content-Type", ct)
	_, _ = w.Write(out)
}

func writeTwirpError(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(`{"code":"` + code + `","msg":"` + msg + `"}`))
}

func TestRoster_devolveAsIdentidades(t *testing.T) {
	var gotRoom, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != listPath {
			t.Errorf("caminho inesperado: %s", r.URL.Path)
		}
		gotRoom, gotAuth = readRoom(t, r), r.Header.Get("Authorization")
		writeList(t, w, r, "ana-1", "", "beto-2") // a identidade vazia é ignorada
	}))
	defer srv.Close()

	ids, err := NewLiveKitRoster(srv.URL, "key", "secret-secret-secret-secret-1234", StaticRooms("sala-dos-amigos")).Identities(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 2 || ids[0] != "ana-1" || ids[1] != "beto-2" {
		t.Errorf("identidades: %v", ids)
	}
	if gotRoom != "sala-dos-amigos" {
		t.Errorf("sala pedida = %q", gotRoom)
	}
	if !strings.HasPrefix(gotAuth, "Bearer ") || len(gotAuth) < 20 {
		t.Errorf("faltou o token de autorização: %q", gotAuth)
	}
}

func TestRoster_notFoundViraListaVazia(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeTwirpError(w, http.StatusNotFound, "not_found", "requested room does not exist")
	}))
	defer srv.Close()

	ids, err := NewLiveKitRoster(srv.URL, "key", "secret-secret-secret-secret-1234", StaticRooms("sala")).Identities(context.Background())
	if err != nil || len(ids) != 0 {
		t.Fatalf("sala inexistente deveria ser lista vazia sem erro: ids=%v err=%v", ids, err)
	}
}

func TestRoster_outroErroViraFalha(t *testing.T) {
	const secret = "secret-secret-secret-secret-1234"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeTwirpError(w, http.StatusInternalServerError, "internal", "algo deu errado")
	}))
	defer srv.Close()

	_, err := NewLiveKitRoster(srv.URL, "key", secret, StaticRooms("sala")).Identities(context.Background())
	if err == nil {
		t.Fatal("um erro do servidor deveria ser falha")
	}
	if strings.Contains(err.Error(), secret) {
		t.Errorf("o erro vazou o segredo: %v", err)
	}
}

func TestRoster_semServidorEFalha(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close() // ninguém escutando

	if _, err := NewLiveKitRoster(url, "key", "secret-secret-secret-secret-1234", StaticRooms("sala")).Identities(context.Background()); err == nil {
		t.Fatal("sem servidor deveria falhar, não devolver lista vazia")
	}
}

func TestRoster_urlWsEAceita(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeList(t, w, r, "ana-1")
	}))
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") // http://... -> ws://...
	ids, err := NewLiveKitRoster(wsURL, "key", "secret-secret-secret-secret-1234", StaticRooms("sala")).Identities(context.Background())
	if err != nil || len(ids) != 1 || ids[0] != "ana-1" {
		t.Fatalf("ids=%v err=%v", ids, err)
	}
}
