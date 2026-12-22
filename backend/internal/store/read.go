package store

import (
	"context"
	"database/sql"
	"time"
)

// ListSessions devolve até limit sessões, da mais nova para a mais antiga.
// beforeID == 0 começa do topo; senão devolve só as de id menor que beforeID.
func (s *Store) ListSessions(ctx context.Context, beforeID int64, limit int) ([]Session, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT s.id, s.identity, s.name, s.room, s.participant_sid, s.joined_at, s.left_at, s.end_reason,
		  (SELECT count(*) FROM session_events e WHERE e.session_id = s.id AND e.type = 'reconnected'),
		  (SELECT count(*) FROM session_events e WHERE e.session_id = s.id AND e.type = 'media_error')
		FROM sessions s
		WHERE (? = 0 OR s.id < ?)
		ORDER BY s.id DESC LIMIT ?`, beforeID, beforeID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Session
	for rows.Next() {
		var (
			x      Session
			joined int64
			left   sql.NullInt64
		)
		if err := rows.Scan(&x.ID, &x.Identity, &x.Name, &x.Room, &x.ParticipantSID, &joined, &left, &x.EndReason,
			&x.Reconnects, &x.MediaErrors); err != nil {
			return nil, err
		}
		x.JoinedAt = time.UnixMilli(joined)
		if left.Valid {
			t := time.UnixMilli(left.Int64)
			x.LeftAt = &t
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// ListSessionEvents devolve os eventos da sessão em ordem cronológica.
func (s *Store) ListSessionEvents(ctx context.Context, sessionID int64) ([]SessionEvent, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, session_id, type, occurred_at, detail FROM session_events
		WHERE session_id = ? ORDER BY occurred_at, id`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SessionEvent
	for rows.Next() {
		var (
			e        SessionEvent
			sid      sql.NullInt64
			occurred int64
			detail   string
		)
		if err := rows.Scan(&e.ID, &sid, &e.Type, &occurred, &detail); err != nil {
			return nil, err
		}
		if sid.Valid {
			v := sid.Int64
			e.SessionID = &v
		}
		e.OccurredAt = time.UnixMilli(occurred)
		e.Detail = []byte(detail)
		out = append(out, e)
	}
	return out, rows.Err()
}

// CloseStale fecha, com end_reason "timeout", as sessões abertas que entraram
// antes de joinedBefore. A saída gravada é a do último evento conhecido da
// sessão (ou a entrada, se não há nenhum), e não a hora da varredura: assim uma
// sessão presa não parece ter durado as 12 horas do limite. Devolve quantas fechou.
func (s *Store) CloseStale(ctx context.Context, joinedBefore time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx, `
		UPDATE sessions SET end_reason = 'timeout', left_at = MAX(joined_at,
		  COALESCE((SELECT MAX(occurred_at) FROM session_events WHERE session_id = sessions.id), 0))
		WHERE left_at IS NULL AND joined_at < ?`, joinedBefore.UnixMilli())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// PurgeBefore apaga o que é mais antigo que cutoff: sessões fechadas (com seus
// eventos), mensagens do chat, eventos órfãos e eventos brutos já processados. Sessões abertas e
// eventos ainda não processados nunca são apagados. Devolve quantas sessões saíram.
func (s *Store) PurgeBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	var removed int64
	err := s.InTx(ctx, func(tx *Tx) error {
		ms := cutoff.UnixMilli()
		if _, err := tx.tx.ExecContext(ctx, `
			DELETE FROM session_events WHERE session_id IN
			  (SELECT id FROM sessions WHERE left_at IS NOT NULL AND left_at < ?)`, ms); err != nil {
			return err
		}
		if _, err := tx.tx.ExecContext(ctx,
			`DELETE FROM session_events WHERE session_id IS NULL AND occurred_at < ?`, ms); err != nil {
			return err
		}
		res, err := tx.tx.ExecContext(ctx, `DELETE FROM sessions WHERE left_at IS NOT NULL AND left_at < ?`, ms)
		if err != nil {
			return err
		}
		if removed, err = res.RowsAffected(); err != nil {
			return err
		}
		if _, err := tx.tx.ExecContext(ctx, `DELETE FROM chat_messages WHERE sent_at < ?`, ms); err != nil {
			return err
		}
		_, err = tx.tx.ExecContext(ctx, `DELETE FROM events_raw WHERE processed_at IS NOT NULL AND received_at < ?`, ms)
		return err
	})
	return removed, err
}

// Stats resume o estado do banco para as métricas.
type Stats struct {
	Pending         int64      // eventos brutos ainda sem processed_at
	OldestPendingAt *time.Time // received_at do mais antigo pendente; nil se não há
	OpenSessions    int64      // sessões com left_at nulo
}

// Stats lê os três números numa única consulta.
func (s *Store) Stats(ctx context.Context) (Stats, error) {
	var (
		st     Stats
		oldest sql.NullInt64
	)
	err := s.db.QueryRowContext(ctx, `
		SELECT
		  (SELECT count(*) FROM events_raw WHERE processed_at IS NULL),
		  (SELECT min(received_at) FROM events_raw WHERE processed_at IS NULL),
		  (SELECT count(*) FROM sessions WHERE left_at IS NULL)`).
		Scan(&st.Pending, &oldest, &st.OpenSessions)
	if err != nil {
		return Stats{}, err
	}
	if oldest.Valid {
		t := time.UnixMilli(oldest.Int64)
		st.OldestPendingAt = &t
	}
	return st, nil
}
