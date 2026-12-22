package store

import (
	"context"
	"database/sql"
	"time"
)

// Tx são as operações que o worker faz dentro de uma transação.
type Tx struct {
	tx *sql.Tx
}

// Join descreve a entrada de um participante.
type Join struct {
	SID, Identity, Name, Room string
	JoinedAt                  time.Time
}

// InTx executa fn numa transação: commit se fn devolve nil, rollback caso contrário.
func (s *Store) InTx(ctx context.Context, fn func(tx *Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() // sem efeito depois do Commit
	if err := fn(&Tx{tx: tx}); err != nil {
		return err
	}
	return tx.Commit()
}

// UpsertJoin cria a sessão do participante ou devolve o id da que já existe
// (por participant_sid), sem alterá-la.
func (t *Tx) UpsertJoin(ctx context.Context, j Join) (int64, error) {
	if _, err := t.tx.ExecContext(ctx, `
		INSERT INTO sessions (identity, name, participant_sid, joined_at, room)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(participant_sid) DO NOTHING`,
		j.Identity, j.Name, j.SID, j.JoinedAt.UnixMilli(), j.Room); err != nil {
		return 0, err
	}
	var id int64
	err := t.tx.QueryRowContext(ctx, `SELECT id FROM sessions WHERE participant_sid = ?`, j.SID).Scan(&id)
	return id, err
}

// CloseSession fecha a sessão de sid. Só age se ela ainda estiver aberta, então
// o primeiro motivo real de fim é o que vale. A única exceção é a saída estimada
// pela reconciliação (end_reason 'reconciled'): ela é um palpite, e o aviso real
// do LiveKit, se chegar depois (um reenvio depois de o backend voltar), o substitui.
func (t *Tx) CloseSession(ctx context.Context, sid string, leftAt time.Time, reason string) error {
	_, err := t.tx.ExecContext(ctx,
		`UPDATE sessions SET left_at = ?, end_reason = ?
		 WHERE participant_sid = ? AND (left_at IS NULL OR end_reason = 'reconciled')`,
		leftAt.UnixMilli(), reason, sid)
	return err
}

// FindSession devolve a sessão da identidade a que um evento do navegador
// pertence: a aberta mais recente ou, se não há aberta, a fechada mais recente.
// A identidade leva um sufixo aleatório por token, então a última sessão dela é
// a certa; e o último lote de uma aba que fecha costuma chegar depois do
// participant_left, quando a sessão já está fechada.
func (t *Tx) FindSession(ctx context.Context, identity string) (id int64, ok bool, err error) {
	err = t.tx.QueryRowContext(ctx, `
		SELECT id FROM sessions WHERE identity = ?
		ORDER BY (left_at IS NULL) DESC, joined_at DESC, id DESC LIMIT 1`, identity).Scan(&id)
	if err == sql.ErrNoRows {
		return 0, false, nil
	}
	return id, err == nil, err
}

// InsertSessionEvent grava um fato da sessão; SessionID nil grava um órfão.
func (t *Tx) InsertSessionEvent(ctx context.Context, e SessionEvent) error {
	detail := string(e.Detail)
	if detail == "" {
		detail = "{}"
	}
	_, err := t.tx.ExecContext(ctx,
		`INSERT INTO session_events (session_id, type, occurred_at, detail) VALUES (?, ?, ?, ?)`,
		e.SessionID, e.Type, e.OccurredAt.UnixMilli(), detail)
	return err
}

// MarkProcessed marca o evento bruto como aplicado.
func (t *Tx) MarkProcessed(ctx context.Context, rawID int64, at time.Time) error {
	_, err := t.tx.ExecContext(ctx, `UPDATE events_raw SET processed_at = ? WHERE id = ?`, at.UnixMilli(), rawID)
	return err
}

// BumpAttempts conta mais uma tentativa de aplicar o evento bruto.
func (t *Tx) BumpAttempts(ctx context.Context, rawID int64) error {
	_, err := t.tx.ExecContext(ctx, `UPDATE events_raw SET attempts = attempts + 1 WHERE id = ?`, rawID)
	return err
}
