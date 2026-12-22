// Package worker aplica os eventos gravados na caixa de saída às sessões,
// reprocessa o que ficou pendente e limpa o que ficou velho.
package worker

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"videocall/internal/metrics"
	"videocall/internal/store"
)

const defaultMaxAttempts = 6

// Processor aplica um evento bruto às tabelas de sessões.
type Processor struct {
	Store *store.Store
	Log   *slog.Logger
	Now   func() time.Time
	// MaxAttempts é quantas vezes um evento do navegador espera pela sessão
	// antes de virar órfão (padrão 6).
	MaxAttempts int
	// Metrics é opcional: nulo = sem métricas.
	Metrics *metrics.Metrics
}

// livekitPayload é o payload gravado pelos eventos de origem "livekit".
type livekitPayload struct {
	Name     string `json:"name"`
	Room     string `json:"room"`
	JoinedAt int64  `json:"joined_at"` // ms Unix
}

func (p *Processor) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func (p *Processor) maxAttempts() int {
	if p.MaxAttempts > 0 {
		return p.MaxAttempts
	}
	return defaultMaxAttempts
}

// Apply aplica ev numa transação e o marca como processado. Eventos já
// processados não fazem nada. Um evento do navegador que ainda não tem sessão
// fica pendente (mais uma tentativa) até passar do limite, quando vira órfão.
func (p *Processor) Apply(ctx context.Context, ev store.RawEvent) error {
	if ev.ProcessedAt != nil {
		return nil
	}
	start := time.Now()
	result := metrics.ResultApplied
	err := p.Store.InTx(ctx, func(tx *store.Tx) error {
		var err error
		result, err = p.apply(ctx, tx, ev)
		return err
	})
	if err != nil {
		result = metrics.ResultError
	}
	p.Metrics.EventApplied(ev.Type, result, time.Since(start))
	return err
}

// apply faz o trabalho de Apply dentro da transação e diz o que aconteceu:
// applied, waiting, orphaned ou ignored.
func (p *Processor) apply(ctx context.Context, tx *store.Tx, ev store.RawEvent) (string, error) {
	result := metrics.ResultApplied
	switch ev.Type {
	case "participant_joined":
		if ev.ParticipantSID == "" {
			p.Log.Warn("evento sem participant_sid ignorado", "type", ev.Type, "raw_id", ev.ID)
			result = metrics.ResultIgnored
			break
		}
		if _, err := tx.UpsertJoin(ctx, p.join(ev)); err != nil {
			return "", err
		}
	case "participant_left":
		r, err := p.leave(ctx, tx, ev, "left")
		if err != nil {
			return "", err
		}
		result = r
	case "participant_connection_aborted":
		r, err := p.leave(ctx, tx, ev, "aborted")
		if err != nil {
			return "", err
		}
		result = r
	case "reconnecting", "reconnected", "connection_quality", "media_error", "device_changed":
		r, err := p.attach(ctx, tx, ev)
		if err != nil {
			return "", err
		}
		if r == metrics.ResultWaiting {
			return r, nil // sem MarkProcessed: a varredura tenta de novo
		}
		result = r
	default:
		p.Log.Warn("tipo de evento desconhecido ignorado", "type", ev.Type, "raw_id", ev.ID)
		result = metrics.ResultIgnored
	}
	return result, tx.MarkProcessed(ctx, ev.ID, p.now())
}

// join monta a entrada a partir do evento; o payload tem prioridade sobre o
// horário em que o evento foi recebido.
func (p *Processor) join(ev store.RawEvent) store.Join {
	var pl livekitPayload
	_ = json.Unmarshal(ev.Payload, &pl)
	name := pl.Name
	if name == "" {
		name = ev.Identity
	}
	joined := ev.OccurredAt
	if pl.JoinedAt > 0 {
		joined = time.UnixMilli(pl.JoinedAt)
	}
	return store.Join{SID: ev.ParticipantSID, Identity: ev.Identity, Name: name, Room: pl.Room, JoinedAt: joined}
}

// leave cria a sessão se ela ainda não existe (saída chegou antes da entrada)
// e a fecha com o motivo dado.
func (p *Processor) leave(ctx context.Context, tx *store.Tx, ev store.RawEvent, reason string) (string, error) {
	if ev.ParticipantSID == "" {
		p.Log.Warn("evento sem participant_sid ignorado", "type", ev.Type, "raw_id", ev.ID)
		return metrics.ResultIgnored, nil
	}
	if _, err := tx.UpsertJoin(ctx, p.join(ev)); err != nil {
		return "", err
	}
	return metrics.ResultApplied, tx.CloseSession(ctx, ev.ParticipantSID, ev.OccurredAt, reason)
}

// attach liga um evento do navegador à sessão da identidade (aberta, ou a última
// fechada). Devolve
// waiting quando ainda não há sessão e o evento deve esperar, orphaned quando
// passou do limite de tentativas, applied quando achou a sessão.
func (p *Processor) attach(ctx context.Context, tx *store.Tx, ev store.RawEvent) (string, error) {
	id, ok, err := tx.FindSession(ctx, ev.Identity)
	if err != nil {
		return "", err
	}
	se := store.SessionEvent{Type: ev.Type, OccurredAt: ev.OccurredAt, Detail: ev.Payload}
	result := metrics.ResultApplied
	switch {
	case ok:
		se.SessionID = &id
	case ev.Attempts < p.maxAttempts():
		return metrics.ResultWaiting, tx.BumpAttempts(ctx, ev.ID)
	default:
		p.Log.Info("evento do navegador sem sessão virou órfão", "type", ev.Type, "raw_id", ev.ID)
		result = metrics.ResultOrphaned
	}
	return result, tx.InsertSessionEvent(ctx, se)
}
