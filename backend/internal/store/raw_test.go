package store

import (
	"context"
	"testing"
	"time"
)

func rawEv(key string) RawEvent {
	return RawEvent{
		Source: "livekit", DedupKey: key, Type: "participant_joined", Identity: "Rafa-ab12",
		ParticipantSID: "PA_1", OccurredAt: time.UnixMilli(1_700_000_000_000),
		ReceivedAt: time.UnixMilli(1_700_000_001_000), Payload: []byte(`{"name":"Rafa"}`),
	}
}

func TestInsertRaw_duplicataNaoInsere(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	id1, ins1, err := s.InsertRaw(ctx, rawEv("k1"))
	if err != nil || !ins1 {
		t.Fatalf("primeiro insert: id=%d inserted=%v err=%v", id1, ins1, err)
	}
	id2, ins2, err := s.InsertRaw(ctx, rawEv("k1"))
	if err != nil {
		t.Fatal(err)
	}
	if ins2 || id2 != id1 {
		t.Fatalf("duplicata: inserted=%v id=%d, queria false e %d", ins2, id2, id1)
	}
	var n int
	s.db.QueryRow(`SELECT count(*) FROM events_raw`).Scan(&n)
	if n != 1 {
		t.Fatalf("linhas = %d, queria 1", n)
	}
}

func TestGetRaw_idaEVolta(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	want := rawEv("k1")
	id, _, _ := s.InsertRaw(ctx, want)
	got, err := s.GetRaw(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != id || got.Source != want.Source || got.DedupKey != "k1" || got.Type != want.Type ||
		got.Identity != want.Identity || got.ParticipantSID != "PA_1" ||
		!got.OccurredAt.Equal(want.OccurredAt) || !got.ReceivedAt.Equal(want.ReceivedAt) ||
		string(got.Payload) != `{"name":"Rafa"}` || got.ProcessedAt != nil || got.Attempts != 0 {
		t.Fatalf("got %+v", got)
	}
}

func TestListUnprocessed_ordemELimite(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	var ids []int64
	for _, k := range []string{"a", "b", "c"} {
		id, _, _ := s.InsertRaw(ctx, rawEv(k))
		ids = append(ids, id)
	}
	if _, err := s.db.Exec(`UPDATE events_raw SET processed_at = 1 WHERE id = ?`, ids[0]); err != nil {
		t.Fatal(err)
	}
	got, err := s.ListUnprocessed(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != ids[1] || got[1].ID != ids[2] {
		t.Fatalf("lista = %+v", got)
	}
	got, _ = s.ListUnprocessed(ctx, 1)
	if len(got) != 1 || got[0].ID != ids[1] {
		t.Fatalf("limite 1: %+v", got)
	}
}
