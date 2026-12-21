package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

var t0 = time.UnixMilli(1_700_000_000_000)

func mustJoin(t *testing.T, s *Store, sid, identity string, joined time.Time) int64 {
	t.Helper()
	var id int64
	err := s.InTx(context.Background(), func(tx *Tx) error {
		var err error
		id, err = tx.UpsertJoin(context.Background(), Join{SID: sid, Identity: identity, Name: identity, JoinedAt: joined})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func countRows(t *testing.T, s *Store, table string) int {
	t.Helper()
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM ` + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestInTx_rollbackEmErro(t *testing.T) {
	s := openTemp(t)
	boom := errors.New("boom")
	err := s.InTx(context.Background(), func(tx *Tx) error {
		if _, err := tx.UpsertJoin(context.Background(), Join{SID: "PA_1", Identity: "a", Name: "a", JoinedAt: t0}); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	if n := countRows(t, s, "sessions"); n != 0 {
		t.Fatalf("sessions = %d depois do rollback", n)
	}
}

func TestUpsertJoin_idempotente(t *testing.T) {
	s := openTemp(t)
	id1 := mustJoin(t, s, "PA_1", "Rafa-1", t0)
	var id2 int64
	s.InTx(context.Background(), func(tx *Tx) error {
		id2, _ = tx.UpsertJoin(context.Background(), Join{SID: "PA_1", Identity: "Outro", Name: "Outro", JoinedAt: t0.Add(time.Hour)})
		return nil
	})
	if id1 != id2 || countRows(t, s, "sessions") != 1 {
		t.Fatalf("ids %d/%d, linhas %d", id1, id2, countRows(t, s, "sessions"))
	}
	var name string
	var joined int64
	s.db.QueryRow(`SELECT name, joined_at FROM sessions WHERE id = ?`, id1).Scan(&name, &joined)
	if name != "Rafa-1" || joined != t0.UnixMilli() {
		t.Fatalf("sessão alterada pelo segundo upsert: %q %d", name, joined)
	}
}

func TestCloseSession_soUmaVez(t *testing.T) {
	s := openTemp(t)
	id := mustJoin(t, s, "PA_1", "a", t0)
	ctx := context.Background()
	s.InTx(ctx, func(tx *Tx) error {
		if err := tx.CloseSession(ctx, "PA_1", t0.Add(time.Minute), "left"); err != nil {
			return err
		}
		return tx.CloseSession(ctx, "PA_1", t0.Add(time.Hour), "aborted")
	})
	var left int64
	var reason string
	s.db.QueryRow(`SELECT left_at, end_reason FROM sessions WHERE id = ?`, id).Scan(&left, &reason)
	if left != t0.Add(time.Minute).UnixMilli() || reason != "left" {
		t.Fatalf("left_at=%d reason=%q", left, reason)
	}
}

func TestFindSession_prefereAbertaMaisRecente(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	mustJoin(t, s, "PA_1", "a", t0)
	newest := mustJoin(t, s, "PA_2", "a", t0.Add(time.Minute))
	closed := mustJoin(t, s, "PA_3", "a", t0.Add(time.Hour))
	mustJoin(t, s, "PA_4", "b", t0.Add(2*time.Hour))
	s.InTx(ctx, func(tx *Tx) error { return tx.CloseSession(ctx, "PA_3", t0.Add(2*time.Hour), "left") })
	_ = closed

	var got int64
	var ok, okNone bool
	s.InTx(ctx, func(tx *Tx) error {
		got, ok, _ = tx.FindSession(ctx, "a")
		_, okNone, _ = tx.FindSession(ctx, "ninguem")
		return nil
	})
	if !ok || got != newest {
		t.Fatalf("got=%d ok=%v, queria %d", got, ok, newest)
	}
	if okNone {
		t.Fatal("identidade desconhecida não deveria achar sessão")
	}
}

func TestFindSession_semAbertaUsaAFechadaMaisRecente(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	mustJoin(t, s, "PA_1", "a", t0)
	newest := mustJoin(t, s, "PA_2", "a", t0.Add(time.Hour))
	s.InTx(ctx, func(tx *Tx) error {
		if err := tx.CloseSession(ctx, "PA_1", t0.Add(time.Minute), "left"); err != nil {
			return err
		}
		return tx.CloseSession(ctx, "PA_2", t0.Add(2*time.Hour), "left")
	})
	var got int64
	var ok bool
	s.InTx(ctx, func(tx *Tx) error { got, ok, _ = tx.FindSession(ctx, "a"); return nil })
	if !ok || got != newest {
		t.Fatalf("got=%d ok=%v, queria a fechada mais recente %d", got, ok, newest)
	}
}

func TestInsertSessionEvent_comEOrfao(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	id := mustJoin(t, s, "PA_1", "a", t0)
	err := s.InTx(ctx, func(tx *Tx) error {
		if err := tx.InsertSessionEvent(ctx, SessionEvent{SessionID: &id, Type: "reconnected", OccurredAt: t0, Detail: []byte(`{}`)}); err != nil {
			return err
		}
		return tx.InsertSessionEvent(ctx, SessionEvent{Type: "media_error", OccurredAt: t0, Detail: []byte(`{"kind":"camera"}`)})
	})
	if err != nil {
		t.Fatal(err)
	}
	var withSession, orphans int
	s.db.QueryRow(`SELECT count(*) FROM session_events WHERE session_id IS NOT NULL`).Scan(&withSession)
	s.db.QueryRow(`SELECT count(*) FROM session_events WHERE session_id IS NULL`).Scan(&orphans)
	if withSession != 1 || orphans != 1 {
		t.Fatalf("com sessão=%d órfãos=%d", withSession, orphans)
	}
}

func TestMarkProcessedEBumpAttempts(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	id, _, _ := s.InsertRaw(ctx, rawEv("k"))
	err := s.InTx(ctx, func(tx *Tx) error {
		if err := tx.BumpAttempts(ctx, id); err != nil {
			return err
		}
		return tx.MarkProcessed(ctx, id, t0)
	})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetRaw(ctx, id)
	if got.Attempts != 1 || got.ProcessedAt == nil || !got.ProcessedAt.Equal(t0) {
		t.Fatalf("got %+v", got)
	}
}
