package worker

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"videocall/internal/store"
)

var t0 = time.UnixMilli(1_700_000_000_000)

type env struct {
	t    *testing.T
	path string
	st   *store.Store
	p    *Processor
}

func newEnv(t *testing.T) *env {
	t.Helper()
	path := filepath.Join(t.TempDir(), "t.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	p := &Processor{Store: st, Log: slog.Default(), Now: func() time.Time { return t0.Add(24 * time.Hour) }, MaxAttempts: 2}
	return &env{t: t, path: path, st: st, p: p}
}

var seq int

// raw grava um evento bruto e devolve o id.
func (e *env) raw(source, typ, identity, sid string, at time.Time, payload string) int64 {
	e.t.Helper()
	seq++
	id, _, err := e.st.InsertRaw(context.Background(), store.RawEvent{
		Source: source, DedupKey: fmt.Sprintf("k%d", seq), Type: typ, Identity: identity,
		ParticipantSID: sid, OccurredAt: at, ReceivedAt: at, Payload: []byte(payload),
	})
	if err != nil {
		e.t.Fatal(err)
	}
	return id
}

// apply relê o evento do banco (como o Runner faz) e o aplica.
func (e *env) apply(id int64) store.RawEvent {
	e.t.Helper()
	ev, err := e.st.GetRaw(context.Background(), id)
	if err != nil {
		e.t.Fatal(err)
	}
	if err := e.p.Apply(context.Background(), ev); err != nil {
		e.t.Fatalf("Apply: %v", err)
	}
	ev, _ = e.st.GetRaw(context.Background(), id)
	return ev
}

func (e *env) sessions() []store.Session {
	e.t.Helper()
	s, err := e.st.ListSessions(context.Background(), 0, 100)
	if err != nil {
		e.t.Fatal(err)
	}
	return s
}

// count roda um SELECT count(*) por uma conexão à parte (leitura).
func (e *env) count(query string, args ...any) int {
	e.t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(e.path))
	if err != nil {
		e.t.Fatal(err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRow(query, args...).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func joinedPayload(name string, at time.Time) string {
	return fmt.Sprintf(`{"name":%q,"joined_at":%d}`, name, at.UnixMilli())
}

func TestApply_joinedELeft(t *testing.T) {
	e := newEnv(t)
	e.apply(e.raw("livekit", "participant_joined", "Rafa-1", "PA_1", t0, joinedPayload("Rafa", t0)))
	left := e.raw("livekit", "participant_left", "Rafa-1", "PA_1", t0.Add(45*time.Second), joinedPayload("Rafa", t0))
	ev := e.apply(left)
	ss := e.sessions()
	if len(ss) != 1 {
		t.Fatalf("sessões = %d", len(ss))
	}
	s := ss[0]
	if s.Name != "Rafa" || !s.JoinedAt.Equal(t0) || s.LeftAt == nil || !s.LeftAt.Equal(t0.Add(45*time.Second)) || s.EndReason != "left" {
		t.Fatalf("sessão: %+v", s)
	}
	if ev.ProcessedAt == nil {
		t.Fatal("evento deveria estar processado")
	}
}

func TestApply_leftAntesDoJoined(t *testing.T) {
	e := newEnv(t)
	e.apply(e.raw("livekit", "participant_left", "Rafa-1", "PA_1", t0.Add(time.Minute), joinedPayload("Rafa", t0)))
	e.apply(e.raw("livekit", "participant_joined", "Rafa-1", "PA_1", t0, joinedPayload("Rafa", t0)))
	ss := e.sessions()
	if len(ss) != 1 {
		t.Fatalf("sessões = %d", len(ss))
	}
	s := ss[0]
	if !s.JoinedAt.Equal(t0) || s.LeftAt == nil || !s.LeftAt.Equal(t0.Add(time.Minute)) || s.EndReason != "left" {
		t.Fatalf("sessão deveria ficar fechada com o joined_at do payload: %+v", s)
	}
}

func TestApply_naoDuplicaSessao(t *testing.T) {
	e := newEnv(t)
	id := e.raw("livekit", "participant_joined", "Rafa-1", "PA_1", t0, joinedPayload("Rafa", t0))
	e.apply(id)
	e.apply(id) // relido: já processado, não faz nada
	// evento obsoleto na memória (ProcessedAt nil) também é inofensivo
	stale, _ := e.st.GetRaw(context.Background(), id)
	stale.ProcessedAt = nil
	if err := e.p.Apply(context.Background(), stale); err != nil {
		t.Fatal(err)
	}
	if n := len(e.sessions()); n != 1 {
		t.Fatalf("sessões = %d, queria 1", n)
	}
}

func TestApply_abortada(t *testing.T) {
	e := newEnv(t)
	e.apply(e.raw("livekit", "participant_joined", "a-1", "PA_1", t0, joinedPayload("a", t0)))
	e.apply(e.raw("livekit", "participant_connection_aborted", "a-1", "PA_1", t0.Add(time.Minute), joinedPayload("a", t0)))
	if s := e.sessions()[0]; s.EndReason != "aborted" || s.LeftAt == nil {
		t.Fatalf("sessão: %+v", s)
	}
}

func TestApply_eventoDoNavegadorEsperaSessao(t *testing.T) {
	e := newEnv(t)
	br := e.raw("browser", "reconnected", "Rafa-1", "", t0.Add(time.Second), `{}`)
	ev := e.apply(br)
	if ev.ProcessedAt != nil || ev.Attempts != 1 {
		t.Fatalf("deveria esperar: processed=%v attempts=%d", ev.ProcessedAt, ev.Attempts)
	}
	e.apply(e.raw("livekit", "participant_joined", "Rafa-1", "PA_1", t0, joinedPayload("Rafa", t0)))
	ev = e.apply(br)
	if ev.ProcessedAt == nil {
		t.Fatal("depois do join o evento deveria ser aplicado")
	}
	if n := e.sessions()[0].Reconnects; n != 1 {
		t.Fatalf("reconnects = %d", n)
	}
}

// Ao fechar a aba o último lote do navegador costuma chegar depois do
// participant_left: ele pertence à sessão que acabou de fechar, não é órfão.
func TestApply_eventoDepoisDaSaidaVaiParaASessaoFechada(t *testing.T) {
	e := newEnv(t)
	e.apply(e.raw("livekit", "participant_joined", "Rafa-1", "PA_1", t0, joinedPayload("Rafa", t0)))
	e.apply(e.raw("livekit", "participant_left", "Rafa-1", "PA_1", t0.Add(time.Minute), `{}`))
	ev := e.apply(e.raw("browser", "reconnected", "Rafa-1", "", t0.Add(time.Minute+time.Second), `{}`))
	if ev.ProcessedAt == nil {
		t.Fatal("deveria ser aplicado de uma vez, sem esperar")
	}
	if n := e.count(`SELECT count(*) FROM session_events WHERE session_id IS NULL`); n != 0 {
		t.Fatalf("órfãos = %d, queria 0", n)
	}
	if n := e.sessions()[0].Reconnects; n != 1 {
		t.Fatalf("reconnects = %d, queria 1", n)
	}
}

func TestApply_orfaoAposLimite(t *testing.T) {
	e := newEnv(t) // MaxAttempts = 2
	br := e.raw("browser", "media_error", "Fantasma-1", "", t0, `{"kind":"camera"}`)
	e.apply(br)
	e.apply(br)
	if n := e.count(`SELECT count(*) FROM session_events`); n != 0 {
		t.Fatalf("ainda deveria esperar, mas há %d eventos de sessão", n)
	}
	ev := e.apply(br)
	if ev.ProcessedAt == nil {
		t.Fatal("passado o limite deveria ser processado como órfão")
	}
	if n := e.count(`SELECT count(*) FROM session_events WHERE session_id IS NULL AND type = 'media_error'`); n != 1 {
		t.Fatalf("órfãos = %d, queria 1", n)
	}
}

func TestApply_tipoDesconhecidoNaoTravaAFila(t *testing.T) {
	e := newEnv(t)
	ev := e.apply(e.raw("livekit", "track_published", "a-1", "PA_1", t0, `{}`))
	if ev.ProcessedAt == nil {
		t.Fatal("tipo desconhecido deve ser marcado como processado para não ser relido para sempre")
	}
	if len(e.sessions()) != 0 {
		t.Fatal("tipo desconhecido não deve criar sessão")
	}
}

func TestApply_eventoDoLiveKitSemSidEIgnorado(t *testing.T) {
	e := newEnv(t)
	ev := e.apply(e.raw("livekit", "participant_joined", "a-1", "", t0, joinedPayload("a", t0)))
	if ev.ProcessedAt == nil || len(e.sessions()) != 0 {
		t.Fatalf("sem sid: processed=%v sessões=%d", ev.ProcessedAt, len(e.sessions()))
	}
}
