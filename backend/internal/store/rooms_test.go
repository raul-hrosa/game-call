package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestRooms_criarBuscarESenha(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	r, err := s.CreateRoom(ctx, "amigos", "Amigos", "segredo", 4)
	if err != nil {
		t.Fatal(err)
	}
	if r.Slug != "amigos" || r.Name != "Amigos" || r.MaxParticipants != 4 || !r.Open {
		t.Fatalf("sala: %+v", r)
	}
	got, err := s.GetRoom(ctx, "amigos")
	if err != nil {
		t.Fatal(err)
	}
	if !got.CheckPassword("segredo") || got.CheckPassword("errada") || got.CheckPassword("") {
		t.Error("CheckPassword não confere a senha")
	}
	if _, err := s.CreateRoom(ctx, "amigos", "Outra", "x1234", 0); !errors.Is(err, ErrRoomExists) {
		t.Errorf("slug repetido: err = %v", err)
	}
	if _, err := s.GetRoom(ctx, "nao-existe"); !errors.Is(err, ErrRoomNotFound) {
		t.Errorf("sala inexistente: err = %v", err)
	}
}

func TestRooms_atualizarMudaSoOQueFoiPedido(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	if _, err := s.CreateRoom(ctx, "amigos", "Amigos", "segredo", 4); err != nil {
		t.Fatal(err)
	}
	closed, name, pw, max := false, "Novo nome", "outrasenha", 0
	r, err := s.UpdateRoom(ctx, "amigos", RoomUpdate{Open: &closed})
	if err != nil || r.Open || r.Name != "Amigos" || r.MaxParticipants != 4 || !r.CheckPassword("segredo") {
		t.Fatalf("só fechar: %+v err=%v", r, err)
	}
	r, err = s.UpdateRoom(ctx, "amigos", RoomUpdate{Name: &name, Password: &pw, MaxParticipants: &max})
	if err != nil || r.Name != name || r.MaxParticipants != 0 || r.Open || !r.CheckPassword(pw) || r.CheckPassword("segredo") {
		t.Fatalf("nome, senha e limite: %+v err=%v", r, err)
	}
	if _, err := s.UpdateRoom(ctx, "nao-existe", RoomUpdate{Name: &name}); !errors.Is(err, ErrRoomNotFound) {
		t.Errorf("sala inexistente: err = %v", err)
	}
}

func TestRooms_apagarEListar(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	for _, slug := range []string{"b-sala", "a-sala"} {
		if _, err := s.CreateRoom(ctx, slug, slug, "segredo", 0); err != nil {
			t.Fatal(err)
		}
	}
	// uma sessão aberta numa delas aparece em ActiveSessions
	err := s.InTx(ctx, func(tx *Tx) error {
		_, err := tx.UpsertJoin(ctx, Join{SID: "PA_1", Identity: "x-1", Name: "x", Room: "a-sala", JoinedAt: time.Now()})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	rooms, err := s.ListRooms(ctx)
	if err != nil || len(rooms) != 2 {
		t.Fatalf("rooms=%v err=%v", rooms, err)
	}
	for _, r := range rooms {
		want := 0
		if r.Slug == "a-sala" {
			want = 1
		}
		if r.ActiveSessions != want {
			t.Errorf("%s: ActiveSessions = %d, want %d", r.Slug, r.ActiveSessions, want)
		}
	}
	if err := s.DeleteRoom(ctx, "a-sala"); err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.RoomExists(ctx, "a-sala"); ok {
		t.Error("a sala apagada ainda existe")
	}
	if err := s.DeleteRoom(ctx, "a-sala"); !errors.Is(err, ErrRoomNotFound) {
		t.Errorf("apagar de novo: err = %v", err)
	}
	slugs, err := s.RoomSlugs(ctx)
	if err != nil || len(slugs) != 1 || slugs[0] != "b-sala" {
		t.Errorf("slugs = %v err=%v", slugs, err)
	}
}

func TestRooms_EnsureRoomNaoAlteraUmaExistente(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	if err := s.EnsureRoom(ctx, "amigos", "Amigos", "primeira"); err != nil {
		t.Fatal(err)
	}
	if err := s.EnsureRoom(ctx, "amigos", "Amigos", "segunda"); err != nil {
		t.Fatal(err)
	}
	r, _ := s.GetRoom(ctx, "amigos")
	if !r.CheckPassword("primeira") || r.CheckPassword("segunda") {
		t.Error("EnsureRoom sobrescreveu a senha de uma sala existente")
	}
}
