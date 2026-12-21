package worker

import (
	"context"
	"fmt"
	"log/slog"
	"runtime"
	"testing"
	"time"
)

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("tempo esgotado esperando: %s", what)
}

func (e *env) pending() int {
	e.t.Helper()
	evs, err := e.st.ListUnprocessed(context.Background(), 1000)
	if err != nil {
		e.t.Fatal(err)
	}
	return len(evs)
}

// seedJoins grava n eventos participant_joined (sids distintos) sem processar.
func (e *env) seedJoins(n int) []int64 {
	ids := make([]int64, 0, n)
	for i := 0; i < n; i++ {
		ids = append(ids, e.raw("livekit", "participant_joined", fmt.Sprintf("p%d-x", i), fmt.Sprintf("PA_%d", i),
			t0.Add(time.Duration(i)*time.Second), joinedPayload(fmt.Sprintf("p%d", i), t0)))
	}
	return ids
}

func (e *env) runner(queueSize int, sweep time.Duration) *Runner {
	return &Runner{Store: e.st, Proc: e.p, Queue: NewQueue(queueSize), SweepEvery: sweep, Log: slog.Default()}
}

// start roda r em outra goroutine e devolve cancel e a espera pelo fim de Run.
func start(r *Runner) (cancel func(), done <-chan error) {
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan error, 1)
	go func() { ch <- r.Run(ctx) }()
	return cancel, ch
}

func TestQueue_cheiaNaoBloqueia(t *testing.T) {
	q := NewQueue(1)
	if !q.Enqueue(1) {
		t.Fatal("primeiro Enqueue deveria caber")
	}
	finished := make(chan bool)
	go func() { finished <- q.Enqueue(2) }()
	select {
	case ok := <-finished:
		if ok {
			t.Fatal("fila cheia deveria devolver false")
		}
	case <-time.After(time.Second):
		t.Fatal("Enqueue bloqueou com a fila cheia")
	}
	q.Close()
	if q.Enqueue(3) {
		t.Fatal("Enqueue depois do Close deveria devolver false")
	}
	q.Close() // fechar duas vezes não pode entrar em pânico
}

func TestRunner_recuperaAposQueda(t *testing.T) {
	e := newEnv(t)
	e.seedJoins(5) // gravados e nunca processados: o processo anterior "caiu"
	cancel, done := start(e.runner(16, time.Hour))
	waitFor(t, "eventos processados", func() bool { return e.pending() == 0 })
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if n := len(e.sessions()); n != 5 {
		t.Fatalf("sessões = %d, queria 5 (uma por evento)", n)
	}
	// um segundo Runner sobre o mesmo banco não aplica nada de novo
	cancel2, done2 := start(e.runner(16, time.Hour))
	time.Sleep(50 * time.Millisecond)
	cancel2()
	<-done2
	if n := len(e.sessions()); n != 5 {
		t.Fatalf("depois de reiniciar: sessões = %d, queria 5", n)
	}
}

func TestRunner_filaCheiaVarreduraRecupera(t *testing.T) {
	e := newEnv(t)
	e.seedJoins(10)
	cancel, done := start(e.runner(1, 20*time.Millisecond))
	waitFor(t, "varredura processar tudo", func() bool { return e.pending() == 0 })
	cancel()
	<-done
	if n := len(e.sessions()); n != 10 {
		t.Fatalf("sessões = %d, queria 10", n)
	}
}

func TestRunner_encerramentoEsvaziaAFilaESemVazamento(t *testing.T) {
	e := newEnv(t)
	ids := e.seedJoins(20)
	r := e.runner(32, time.Hour)
	for _, id := range ids {
		r.Queue.Enqueue(id)
	}
	before := runtime.NumGoroutine()
	cancel, done := start(r)
	cancel() // cancela já: o que está na fila precisa ser esvaziado antes de Run voltar
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run não terminou depois do cancelamento")
	}
	if n := len(e.sessions()); n != 20 {
		t.Fatalf("sessões = %d, queria 20 (fila esvaziada no encerramento)", n)
	}
	waitFor(t, "goroutines encerradas", func() bool { return runtime.NumGoroutine() <= before })
}

func TestQueue_lenEFullCount(t *testing.T) {
	q := NewQueue(1)
	if q.Len() != 0 || q.FullCount() != 0 {
		t.Fatalf("fila nova: len=%d full=%d", q.Len(), q.FullCount())
	}
	if !q.Enqueue(1) || q.Len() != 1 {
		t.Fatalf("primeiro envio: len=%d", q.Len())
	}
	if q.Enqueue(2) {
		t.Fatal("fila de 1 posição aceitou o segundo")
	}
	if q.FullCount() != 1 {
		t.Fatalf("FullCount = %d, quero 1", q.FullCount())
	}
	q.Close()
	if q.Enqueue(3) {
		t.Fatal("fila fechada aceitou envio")
	}
	if q.FullCount() != 1 {
		t.Fatalf("fila fechada não conta como cheia: FullCount = %d", q.FullCount())
	}
}
