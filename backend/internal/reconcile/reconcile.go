// Package reconcile fecha as sessões que perderam o aviso de saída: de tempos em
// tempos pergunta ao LiveKit quem está na sala e fecha, como "reconciled" e com o
// horário do último evento conhecido, as sessões abertas cujas pessoas sumiram.
//
// O LiveKit só tenta entregar um webhook por cerca de 50 s; se o backend estiver
// fora nesse tempo o participant_left se perde. O reaper cobre isso só depois
// de 12 h e com a duração errada.
package reconcile

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"videocall/internal/errtrack"
	"videocall/internal/metrics"
	"videocall/internal/store"
)

const (
	// DefaultGrace é quanto tempo uma sessão nova fica imune: quem acabou de
	// entrar pode ainda não aparecer na lista do LiveKit.
	DefaultGrace  = 2 * time.Minute
	defaultEvery  = 5 * time.Minute
	rosterTimeout = 10 * time.Second
)

// Roster diz quem está na sala agora. Fica numa interface, do lado de quem a
// usa, para os testes não precisarem do LiveKit.
type Roster interface {
	// Identities devolve as identidades dos participantes presentes. Uma sala
	// sem ninguém devolve lista vazia e nil; qualquer falha devolve erro.
	Identities(ctx context.Context) ([]string, error)
}

// Reconciler compara as sessões abertas com a sala do LiveKit.
type Reconciler struct {
	Store   *store.Store
	Roster  Roster
	Every   time.Duration // padrão 5 min
	Grace   time.Duration // zero usa DefaultGrace
	Now     func() time.Time
	Log     *slog.Logger
	Metrics *metrics.Metrics // opcional: nulo = sem métricas
}

func (r *Reconciler) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

func (r *Reconciler) log() *slog.Logger {
	if r.Log != nil {
		return r.Log
	}
	return slog.Default()
}

// Once faz uma passada. Se o LiveKit falhar, nada é fechado: a passada é
// descartada, conta como erro e devolve o erro.
func (r *Reconciler) Once(ctx context.Context) error {
	now := r.now()

	rctx, cancel := context.WithTimeout(ctx, rosterTimeout)
	present, err := r.Roster.Identities(rctx)
	cancel()
	if err != nil {
		r.Metrics.ReconcileRun(false, now)
		if ctx.Err() == nil { // cancelar no encerramento não é falha
			r.log().Warn("reconciliação: não consegui listar a sala do LiveKit", "err", err)
		}
		return fmt.Errorf("listar participantes: %w", err)
	}

	grace := r.Grace
	if grace <= 0 {
		grace = DefaultGrace
	}
	candidates, err := r.Store.ListReconcilable(ctx, now.Add(-grace), present)
	if err != nil {
		return r.storeFailed(ctx, now, err)
	}
	var closed int64
	for _, s := range candidates {
		ok, err := r.Store.CloseReconciled(ctx, s.ID, s.LastEventAt)
		if err != nil {
			return r.storeFailed(ctx, now, err)
		}
		if ok {
			closed++
		}
	}
	r.Metrics.ReconcileClosed(closed)
	r.Metrics.ReconcileRun(true, now)
	if closed > 0 {
		r.log().Info("sessões reconciliadas", "count", closed)
	}
	return nil
}

func (r *Reconciler) storeFailed(ctx context.Context, now time.Time, err error) error {
	r.Metrics.ReconcileRun(false, now)
	if ctx.Err() == nil {
		r.log().Error("reconciliação", "err", err)
	}
	return err
}

// Run executa Once agora e a cada Every até ctx ser cancelado. Os erros já são
// registrados por Once.
func (r *Reconciler) Run(ctx context.Context) {
	defer errtrack.RecoverAndRepanic()
	every := r.Every
	if every <= 0 {
		every = defaultEvery
	}
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		_ = r.Once(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
