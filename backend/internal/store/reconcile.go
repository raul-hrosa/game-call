package store

import (
	"context"
	"strings"
	"time"
)

// ReconcilableSession é uma sessão aberta que o LiveKit não lista mais: candidata
// a ser fechada pela reconciliação.
type ReconcilableSession struct {
	ID       int64
	Identity string
	JoinedAt time.Time
	// LastEventAt é o último sinal de vida conhecido: o evento mais recente da
	// sessão ou, se não houver nenhum, a entrada. Nunca é anterior à entrada.
	LastEventAt time.Time
}

// ListReconcilable devolve as sessões abertas que entraram antes de joinedBefore,
// cuja identidade não está em present e que não têm evento bruto ainda sem
// processar (um participant_left na fila vence qualquer estimativa). Por id.
func (s *Store) ListReconcilable(ctx context.Context, joinedBefore time.Time, present []string) ([]ReconcilableSession, error) {
	q := `
		SELECT s.id, s.identity, s.joined_at,
		       MAX(s.joined_at, COALESCE((SELECT MAX(e.occurred_at) FROM session_events e WHERE e.session_id = s.id), 0))
		FROM sessions s
		WHERE s.left_at IS NULL AND s.joined_at < ?
		  AND NOT EXISTS (SELECT 1 FROM events_raw r WHERE r.identity = s.identity AND r.processed_at IS NULL)`
	args := []any{joinedBefore.UnixMilli()}
	if len(present) > 0 {
		q += ` AND s.identity NOT IN (?` + strings.Repeat(",?", len(present)-1) + `)`
		for _, id := range present {
			args = append(args, id)
		}
	}
	q += ` ORDER BY s.id`

	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ReconcilableSession
	for rows.Next() {
		var r ReconcilableSession
		var joined, last int64
		if err := rows.Scan(&r.ID, &r.Identity, &joined, &last); err != nil {
			return nil, err
		}
		r.JoinedAt, r.LastEventAt = time.UnixMilli(joined), time.UnixMilli(last)
		out = append(out, r)
	}
	return out, rows.Err()
}

// CloseReconciled fecha a sessão id com end_reason "reconciled" e left_at = leftAt,
// mas só se ela ainda estiver aberta: uma saída real (webhook) nunca é sobrescrita.
// closed diz se alguma linha mudou.
func (s *Store) CloseReconciled(ctx context.Context, id int64, leftAt time.Time) (closed bool, err error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE sessions SET left_at = ?, end_reason = 'reconciled' WHERE id = ? AND left_at IS NULL`,
		leftAt.UnixMilli(), id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}
