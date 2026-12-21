package worker

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"videocall/internal/errtrack"
	"videocall/internal/store"
)

const sweepBatch = 500

// Runner liga a fila ao Processor: um worker lê os ids e aplica os eventos, e
// uma varredura reenfileira o que está no banco sem processar.
type Runner struct {
	Store      *store.Store
	Proc       *Processor
	Queue      *Queue
	SweepEvery time.Duration
	Log        *slog.Logger
}

// Run bloqueia até ctx ser cancelado. Ao cancelar: para a varredura, fecha a
// fila, esvazia o que restou e só então retorna.
func (r *Runner) Run(ctx context.Context) error {
	var wg sync.WaitGroup

	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		defer errtrack.RecoverAndRepanic()
		// o contexto do worker não é cancelado junto: o que já está na fila
		// precisa ser gravado antes de o servidor fechar o banco.
		wctx := context.WithoutCancel(ctx)
		for id := range r.Queue.ch {
			r.handle(wctx, id)
		}
	}()

	wg.Add(1)
	go func() {
		defer wg.Done()
		defer errtrack.RecoverAndRepanic()
		r.sweep(ctx)
		every := r.SweepEvery
		if every <= 0 {
			every = 30 * time.Second
		}
		tick := time.NewTicker(every)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				r.sweep(ctx)
			}
		}
	}()

	<-ctx.Done()
	wg.Wait()
	r.Queue.Close()
	<-workerDone
	return nil
}

func (r *Runner) handle(ctx context.Context, id int64) {
	ev, err := r.Store.GetRaw(ctx, id)
	if err != nil {
		r.Log.Error("ler evento bruto", "raw_id", id, "err", err)
		return
	}
	if err := r.Proc.Apply(ctx, ev); err != nil {
		// o evento continua sem processed_at: a próxima varredura tenta de novo
		r.Log.Error("aplicar evento", "raw_id", id, "type", ev.Type, "err", err)
	}
}

// sweep enfileira os eventos ainda sem processed_at. Fila cheia não é erro:
// o resto fica para a próxima varredura.
func (r *Runner) sweep(ctx context.Context) {
	evs, err := r.Store.ListUnprocessed(ctx, sweepBatch)
	if err != nil {
		if ctx.Err() == nil {
			r.Log.Error("varredura", "err", err)
		}
		return
	}
	for _, ev := range evs {
		if !r.Queue.Enqueue(ev.ID) {
			return
		}
	}
}
