package store

import (
	"context"
	"database/sql"
	"time"
)

const rawColumns = `id, source, dedup_key, type, identity, participant_sid,
	occurred_at, received_at, payload, processed_at, attempts`

type scanner interface{ Scan(dest ...any) error }

func scanRaw(row scanner) (RawEvent, error) {
	var (
		e                  RawEvent
		occurred, received int64
		payload            string
		processed          sql.NullInt64
	)
	if err := row.Scan(&e.ID, &e.Source, &e.DedupKey, &e.Type, &e.Identity, &e.ParticipantSID,
		&occurred, &received, &payload, &processed, &e.Attempts); err != nil {
		return RawEvent{}, err
	}
	e.OccurredAt = time.UnixMilli(occurred)
	e.ReceivedAt = time.UnixMilli(received)
	e.Payload = []byte(payload)
	if processed.Valid {
		t := time.UnixMilli(processed.Int64)
		e.ProcessedAt = &t
	}
	return e, nil
}

// InsertRaw grava e na caixa de saída. Se já existir um evento com a mesma
// DedupKey, nada é gravado e devolve inserted=false com o id da linha existente.
func (s *Store) InsertRaw(ctx context.Context, e RawEvent) (id int64, inserted bool, err error) {
	payload := string(e.Payload)
	if payload == "" {
		payload = "{}"
	}
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO events_raw (source, dedup_key, type, identity, participant_sid, occurred_at, received_at, payload)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(dedup_key) DO NOTHING`,
		e.Source, e.DedupKey, e.Type, e.Identity, e.ParticipantSID,
		e.OccurredAt.UnixMilli(), e.ReceivedAt.UnixMilli(), payload)
	if err != nil {
		return 0, false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, false, err
	}
	if n == 1 {
		id, err = res.LastInsertId()
		return id, true, err
	}
	err = s.db.QueryRowContext(ctx, `SELECT id FROM events_raw WHERE dedup_key = ?`, e.DedupKey).Scan(&id)
	return id, false, err
}

// GetRaw devolve o evento bruto com o id dado.
func (s *Store) GetRaw(ctx context.Context, id int64) (RawEvent, error) {
	return scanRaw(s.db.QueryRowContext(ctx, `SELECT `+rawColumns+` FROM events_raw WHERE id = ?`, id))
}

// ListUnprocessed devolve até limit eventos ainda não processados, do mais antigo ao mais novo.
func (s *Store) ListUnprocessed(ctx context.Context, limit int) ([]RawEvent, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+rawColumns+` FROM events_raw WHERE processed_at IS NULL ORDER BY id LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RawEvent
	for rows.Next() {
		e, err := scanRaw(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
