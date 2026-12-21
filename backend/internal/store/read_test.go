package store

import (
	"context"
	"testing"
	"time"
)

func addEvent(t *testing.T, s *Store, sessionID int64, typ string, at time.Time) {
	t.Helper()
	ctx := context.Background()
	err := s.InTx(ctx, func(tx *Tx) error {
		return tx.InsertSessionEvent(ctx, SessionEvent{SessionID: &sessionID, Type: typ, OccurredAt: at, Detail: []byte(`{}`)})
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestListSessions_contadoresECursor(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	s1 := mustJoin(t, s, "PA_1", "a", t0)
	s2 := mustJoin(t, s, "PA_2", "b", t0.Add(time.Minute))
	s3 := mustJoin(t, s, "PA_3", "c", t0.Add(2*time.Minute))
	addEvent(t, s, s2, "reconnected", t0)
	addEvent(t, s, s2, "reconnected", t0)
	addEvent(t, s, s2, "media_error", t0)
	addEvent(t, s, s2, "reconnecting", t0)

	page1, err := s.ListSessions(ctx, 0, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(page1) != 2 || page1[0].ID != s3 || page1[1].ID != s2 {
		t.Fatalf("página 1: %+v", page1)
	}
	if page1[1].Reconnects != 2 || page1[1].MediaErrors != 1 {
		t.Fatalf("contadores: %+v", page1[1])
	}
	if page1[0].LeftAt != nil || page1[0].Name != "c" || !page1[0].JoinedAt.Equal(t0.Add(2*time.Minute)) {
		t.Fatalf("sessão aberta mal lida: %+v", page1[0])
	}
	page2, _ := s.ListSessions(ctx, s2, 2)
	if len(page2) != 1 || page2[0].ID != s1 {
		t.Fatalf("página 2: %+v", page2)
	}
}

func TestListSessionEvents_ordemECorreto(t *testing.T) {
	s := openTemp(t)
	id := mustJoin(t, s, "PA_1", "a", t0)
	other := mustJoin(t, s, "PA_2", "b", t0)
	addEvent(t, s, id, "reconnected", t0.Add(2*time.Second))
	addEvent(t, s, id, "reconnecting", t0.Add(time.Second))
	addEvent(t, s, other, "device_changed", t0)
	evs, err := s.ListSessionEvents(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 2 || evs[0].Type != "reconnecting" || evs[1].Type != "reconnected" {
		t.Fatalf("eventos: %+v", evs)
	}
}

func TestCloseStale(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	comEvento := mustJoin(t, s, "PA_1", "a", t0)
	semEvento := mustJoin(t, s, "PA_3", "c", t0.Add(time.Minute))
	mustJoin(t, s, "PA_2", "b", t0.Add(10*time.Hour))
	lastEvent := t0.Add(40 * time.Minute)
	if err := s.InTx(ctx, func(tx *Tx) error {
		return tx.InsertSessionEvent(ctx, SessionEvent{SessionID: &comEvento, Type: "reconnected", OccurredAt: lastEvent, Detail: []byte(`{}`)})
	}); err != nil {
		t.Fatal(err)
	}
	now := t0.Add(13 * time.Hour)
	n, err := s.CloseStale(ctx, now.Add(-12*time.Hour))
	if err != nil || n != 2 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	// a saída é a do último evento conhecido (ou a entrada), nunca "agora": senão
	// uma sessão presa pareceria ter durado as 12 horas do limite.
	for id, want := range map[int64]time.Time{comEvento: lastEvent, semEvento: t0.Add(time.Minute)} {
		var left int64
		var reason string
		s.db.QueryRow(`SELECT left_at, end_reason FROM sessions WHERE id = ?`, id).Scan(&left, &reason)
		if reason != "timeout" || left != want.UnixMilli() {
			t.Fatalf("sessão %d: left=%d reason=%q, queria left=%d", id, left, reason, want.UnixMilli())
		}
	}
	if n, _ := s.CloseStale(ctx, now.Add(-12*time.Hour)); n != 0 {
		t.Fatalf("segunda passada fechou %d", n)
	}
}

func TestPurgeBefore_naoApagaAbertasNemPendentes(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	oldClosed := mustJoin(t, s, "PA_1", "a", t0)
	oldOpen := mustJoin(t, s, "PA_2", "b", t0)
	recent := mustJoin(t, s, "PA_3", "c", t0.Add(100*24*time.Hour))
	s.InTx(ctx, func(tx *Tx) error { return tx.CloseSession(ctx, "PA_1", t0.Add(time.Hour), "left") })
	s.InTx(ctx, func(tx *Tx) error { return tx.CloseSession(ctx, "PA_3", t0.Add(101*24*time.Hour), "left") })
	addEvent(t, s, oldClosed, "reconnected", t0)

	oldDone, _, _ := s.InsertRaw(ctx, rawEv("done"))
	oldPending, _, _ := s.InsertRaw(ctx, rawEv("pending"))
	s.InTx(ctx, func(tx *Tx) error { return tx.MarkProcessed(ctx, oldDone, t0) })

	cutoff := t0.Add(50 * 24 * time.Hour)
	// rawEv usa received_at = 1_700_000_001_000, anterior ao corte
	if _, err := s.PurgeBefore(ctx, cutoff); err != nil {
		t.Fatal(err)
	}

	var ids []int64
	rows, _ := s.db.Query(`SELECT id FROM sessions ORDER BY id`)
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	if len(ids) != 2 || ids[0] != oldOpen || ids[1] != recent {
		t.Fatalf("sessões restantes: %v", ids)
	}
	if n := countRows(t, s, "session_events"); n != 0 {
		t.Fatalf("session_events = %d, queria 0 (cascata)", n)
	}
	if _, err := s.GetRaw(ctx, oldDone); err == nil {
		t.Fatal("evento processado e antigo deveria ter sido apagado")
	}
	if _, err := s.GetRaw(ctx, oldPending); err != nil {
		t.Fatalf("evento pendente não pode ser apagado: %v", err)
	}
}

func TestStats_vazio(t *testing.T) {
	s := openTemp(t)
	st, err := s.Stats(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if st.Pending != 0 || st.OpenSessions != 0 || st.OldestPendingAt != nil {
		t.Fatalf("stats vazio: %+v", st)
	}
}

func TestStats_contaPendentesEAbertas(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	for i, at := range []int64{1_700_000_005_000, 1_700_000_002_000, 1_700_000_009_000} {
		e := rawEv(string(rune('a' + i)))
		e.ReceivedAt = time.UnixMilli(at)
		id, _, err := s.InsertRaw(ctx, e)
		if err != nil {
			t.Fatal(err)
		}
		if i == 2 { // o mais novo já foi processado
			s.InTx(ctx, func(tx *Tx) error { return tx.MarkProcessed(ctx, id, t0) })
		}
	}
	mustJoin(t, s, "PA_1", "a", t0)
	mustJoin(t, s, "PA_2", "b", t0)
	s.InTx(ctx, func(tx *Tx) error { return tx.CloseSession(ctx, "PA_2", t0.Add(time.Hour), "left") })

	st, err := s.Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.Pending != 2 || st.OpenSessions != 1 {
		t.Fatalf("stats: %+v", st)
	}
	if st.OldestPendingAt == nil || st.OldestPendingAt.UnixMilli() != 1_700_000_002_000 {
		t.Fatalf("mais antigo pendente: %v", st.OldestPendingAt)
	}
}

func TestStats_bancoFechadoDaErro(t *testing.T) {
	s := openTemp(t)
	s.Close()
	if _, err := s.Stats(context.Background()); err == nil {
		t.Fatal("esperava erro com o banco fechado")
	}
}
