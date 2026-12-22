package store

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func TestChat_guardaEListaAsUltimasEmOrdem(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	for i := 1; i <= 5; i++ {
		err := s.InsertChat(ctx, ChatMessage{MsgID: fmt.Sprint("m", i), Room: "sala", Identity: "Ana-1", Name: "Ana", Message: fmt.Sprint("msg ", i), SentAt: time.Now()})
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := s.InsertChat(ctx, ChatMessage{MsgID: "x", Room: "outra", Identity: "Bia-1", Name: "Bia", Message: "de outra sala", SentAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	got, err := s.ListChat(ctx, "sala", 3)
	if err != nil || len(got) != 3 {
		t.Fatalf("got=%v err=%v", got, err)
	}
	if got[0].Message != "msg 3" || got[2].Message != "msg 5" {
		t.Errorf("deveria devolver as 3 últimas, da mais antiga à mais nova: %v", got)
	}
}

func TestChat_mesmoIdNaoDuplica(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	m := ChatMessage{MsgID: "m1", Room: "sala", Identity: "Ana-1", Name: "Ana", Message: "oi", SentAt: time.Now()}
	for i := 0; i < 2; i++ {
		if err := s.InsertChat(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := s.ListChat(ctx, "sala", 10); len(got) != 1 {
		t.Fatalf("mensagem repetida: %v", got)
	}
}

func TestChat_apagarSalaEPurgeLimpam(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	if _, err := s.CreateRoom(ctx, "sala", "Sala", "segredo", 0); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-100 * 24 * time.Hour)
	for _, m := range []ChatMessage{
		{MsgID: "a", Room: "sala", Identity: "x", Name: "x", Message: "nova", SentAt: time.Now()},
		{MsgID: "b", Room: "velha", Identity: "x", Name: "x", Message: "velha", SentAt: old},
	} {
		if err := s.InsertChat(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.PurgeBefore(ctx, time.Now().Add(-90*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.ListChat(ctx, "velha", 10); len(got) != 0 {
		t.Errorf("a retenção deveria apagar mensagens antigas: %v", got)
	}
	if got, _ := s.ListChat(ctx, "sala", 10); len(got) != 1 {
		t.Errorf("a mensagem nova deveria ficar: %v", got)
	}
	if err := s.DeleteRoom(ctx, "sala"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.ListChat(ctx, "sala", 10); len(got) != 0 {
		t.Errorf("apagar a sala deveria apagar o chat: %v", got)
	}
}
