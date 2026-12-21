package store

import (
	"context"
	"testing"
	"time"
)

func idsOf(list []ReconcilableSession) []int64 {
	out := make([]int64, 0, len(list))
	for _, s := range list {
		out = append(out, s.ID)
	}
	return out
}

func TestListReconcilable_soAusentesAbertasForaDaCarencia(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	mustJoin(t, s, "PA_a", "a", t0)                    // presente
	b := mustJoin(t, s, "PA_b", "b", t0)               // ausente e antiga
	mustJoin(t, s, "PA_c", "c", t0.Add(9*time.Minute)) // ausente e recente
	d := mustJoin(t, s, "PA_d", "d", t0)               // ausente mas já fechada
	if err := s.InTx(ctx, func(tx *Tx) error { return tx.CloseSession(ctx, "PA_d", t0.Add(time.Minute), "left") }); err != nil {
		t.Fatal(err)
	}
	_ = d

	got, err := s.ListReconcilable(ctx, t0.Add(8*time.Minute), []string{"a"})
	if err != nil {
		t.Fatal(err)
	}
	if ids := idsOf(got); len(ids) != 1 || ids[0] != b {
		t.Fatalf("só b deveria voltar, voltou %v", ids)
	}
}

func TestListReconcilable_ultimoEventoOuEntrada(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	b := mustJoin(t, s, "PA_b", "b", t0)
	c := mustJoin(t, s, "PA_c", "c", t0)
	addEvent(t, s, b, "reconnected", t0.Add(time.Minute))
	addEvent(t, s, b, "connection_quality", t0.Add(5*time.Minute))
	addEvent(t, s, b, "device_changed", t0.Add(3*time.Minute))

	got, err := s.ListReconcilable(ctx, t0.Add(time.Hour), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %+v", got)
	}
	byID := map[int64]ReconcilableSession{got[0].ID: got[0], got[1].ID: got[1]}
	if !byID[b].LastEventAt.Equal(t0.Add(5 * time.Minute)) {
		t.Errorf("b: LastEventAt = %v, quero t0+5m", byID[b].LastEventAt)
	}
	if !byID[c].LastEventAt.Equal(t0) || !byID[c].JoinedAt.Equal(t0) || byID[c].Identity != "c" {
		t.Errorf("c sem eventos deveria usar a entrada: %+v", byID[c])
	}
}

func TestListReconcilable_presentVazioTrazTodasAsAusentes(t *testing.T) {
	s := openTemp(t)
	mustJoin(t, s, "PA_a", "a", t0)
	mustJoin(t, s, "PA_b", "b", t0)
	got, err := s.ListReconcilable(context.Background(), t0.Add(time.Hour), []string{})
	if err != nil || len(got) != 2 {
		t.Fatalf("got %+v, err %v", got, err)
	}
}

func TestListReconcilable_pulaIdentidadeComEventoBrutoPendente(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	b := mustJoin(t, s, "PA_b", "b", t0)
	rawID, _, err := s.InsertRaw(ctx, RawEvent{
		Source: "livekit", DedupKey: "k-left-b", Type: "participant_left", Identity: "b",
		ParticipantSID: "PA_b", OccurredAt: t0.Add(time.Minute), ReceivedAt: t0.Add(time.Minute),
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.ListReconcilable(ctx, t0.Add(time.Hour), nil)
	if err != nil || len(got) != 0 {
		t.Fatalf("com evento pendente nada deveria voltar: %+v, err %v", got, err)
	}
	if err := s.InTx(ctx, func(tx *Tx) error { return tx.MarkProcessed(ctx, rawID, t0.Add(2*time.Minute)) }); err != nil {
		t.Fatal(err)
	}
	got, err = s.ListReconcilable(ctx, t0.Add(time.Hour), nil)
	if err != nil || len(got) != 1 || got[0].ID != b {
		t.Fatalf("depois de processado b deveria voltar: %+v, err %v", got, err)
	}
}

func TestCloseReconciled_fechaUmaVezEComMotivo(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	id := mustJoin(t, s, "PA_b", "b", t0)
	closed, err := s.CloseReconciled(ctx, id, t0.Add(4*time.Minute))
	if err != nil || !closed {
		t.Fatalf("primeira chamada: closed=%v err=%v", closed, err)
	}
	page, _ := s.ListSessions(ctx, 0, 10)
	if page[0].EndReason != "reconciled" || page[0].LeftAt == nil || !page[0].LeftAt.Equal(t0.Add(4*time.Minute)) {
		t.Fatalf("sessão: %+v", page[0])
	}
	closed, err = s.CloseReconciled(ctx, id, t0.Add(9*time.Minute))
	if err != nil || closed {
		t.Fatalf("segunda chamada deveria devolver false: closed=%v err=%v", closed, err)
	}
	page, _ = s.ListSessions(ctx, 0, 10)
	if !page[0].LeftAt.Equal(t0.Add(4 * time.Minute)) {
		t.Fatalf("a segunda chamada alterou a saída: %+v", page[0])
	}
}

func TestCloseReconciled_naoSobrescreveSessaoJaFechada(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	id := mustJoin(t, s, "PA_b", "b", t0)
	if err := s.InTx(ctx, func(tx *Tx) error { return tx.CloseSession(ctx, "PA_b", t0.Add(time.Minute), "left") }); err != nil {
		t.Fatal(err)
	}
	closed, err := s.CloseReconciled(ctx, id, t0.Add(10*time.Minute))
	if err != nil || closed {
		t.Fatalf("closed=%v err=%v", closed, err)
	}
	page, _ := s.ListSessions(ctx, 0, 10)
	if page[0].EndReason != "left" || !page[0].LeftAt.Equal(t0.Add(time.Minute)) {
		t.Fatalf("a saída real foi sobrescrita: %+v", page[0])
	}
}

func TestCloseSession_saidaRealSubstituiAEstimada(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	id := mustJoin(t, s, "PA_b", "b", t0)
	if closed, err := s.CloseReconciled(ctx, id, t0.Add(time.Minute)); err != nil || !closed {
		t.Fatalf("closed=%v err=%v", closed, err)
	}
	// o webhook real chega depois da estimativa: ele vale mais
	if err := s.InTx(ctx, func(tx *Tx) error { return tx.CloseSession(ctx, "PA_b", t0.Add(30*time.Minute), "left") }); err != nil {
		t.Fatal(err)
	}
	page, _ := s.ListSessions(ctx, 0, 10)
	if page[0].EndReason != "left" || !page[0].LeftAt.Equal(t0.Add(30*time.Minute)) {
		t.Fatalf("a saída real deveria substituir a estimada: %+v", page[0])
	}
	// e uma segunda saída real não troca a primeira
	if err := s.InTx(ctx, func(tx *Tx) error { return tx.CloseSession(ctx, "PA_b", t0.Add(40*time.Minute), "aborted") }); err != nil {
		t.Fatal(err)
	}
	page, _ = s.ListSessions(ctx, 0, 10)
	if page[0].EndReason != "left" || !page[0].LeftAt.Equal(t0.Add(30*time.Minute)) {
		t.Fatalf("o primeiro motivo real deveria valer: %+v", page[0])
	}
}
