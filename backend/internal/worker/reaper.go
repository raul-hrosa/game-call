package worker

import (
	"context"
	"log/slog"
	"time"

	"videocall/internal/errtrack"
	"videocall/internal/metrics"
	"videocall/internal/store"
)

// Reaper fecha as sessões que ficaram abertas (um webhook de saída perdido) e
// apaga o que passou do prazo de retenção.
type Reaper struct {
	Store      *store.Store
	StaleAfter time.Duration // sessão aberta há mais que isso vira "timeout"
	Retention  time.Duration // dados mais velhos que isso são apagados
	Every      time.Duration
	Now        func() time.Time
	Log        *slog.Logger
	Metrics    *metrics.Metrics // opcional: nulo = sem métricas
}

func (r *Reaper) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

// Once faz uma passada: primeiro fecha as presas, depois apaga as antigas.
func (r *Reaper) Once(ctx context.Context) error {
	now := r.now()
	closed, err := r.Store.CloseStale(ctx, now.Add(-r.StaleAfter), now)
	if err != nil {
		return err
	}
	r.Metrics.SessionsTimedOut(closed)
	if closed > 0 {
		r.Log.Warn("sessões presas fechadas por timeout", "count", closed)
	}
	purged, err := r.Store.PurgeBefore(ctx, now.Add(-r.Retention))
	if err != nil {
		return err
	}
	r.Metrics.SessionsPurged(purged)
	if purged > 0 {
		r.Log.Info("sessões antigas apagadas", "count", purged)
	}
	return nil
}

// Run executa Once agora e a cada Every até ctx ser cancelado.
func (r *Reaper) Run(ctx context.Context) {
	defer errtrack.RecoverAndRepanic()
	every := r.Every
	if every <= 0 {
		every = time.Minute
	}
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		if err := r.Once(ctx); err != nil && ctx.Err() == nil {
			r.Log.Error("reaper", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
