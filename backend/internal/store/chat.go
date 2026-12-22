package store

import (
	"context"
	"time"
)

// ChatMessage é uma mensagem do chat de uma sala.
type ChatMessage struct {
	MsgID    string // id da mensagem no LiveKit
	Room     string
	Identity string
	Name     string
	Message  string
	SentAt   time.Time
}

// InsertChat guarda a mensagem. Repetir o mesmo msg_id na sala não faz nada.
func (s *Store) InsertChat(ctx context.Context, m ChatMessage) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO chat_messages (msg_id, room, identity, name, message, sent_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(room, msg_id) DO NOTHING`,
		m.MsgID, m.Room, m.Identity, m.Name, m.Message, m.SentAt.UnixMilli())
	return err
}

// ListChat devolve as últimas limit mensagens da sala, da mais antiga para a mais nova.
func (s *Store) ListChat(ctx context.Context, room string, limit int) ([]ChatMessage, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT msg_id, room, identity, name, message, sent_at FROM (
		  SELECT id, msg_id, room, identity, name, message, sent_at
		  FROM chat_messages WHERE room = ? ORDER BY id DESC LIMIT ?
		) ORDER BY id`, room, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ChatMessage
	for rows.Next() {
		var (
			m  ChatMessage
			ms int64
		)
		if err := rows.Scan(&m.MsgID, &m.Room, &m.Identity, &m.Name, &m.Message, &ms); err != nil {
			return nil, err
		}
		m.SentAt = time.UnixMilli(ms)
		out = append(out, m)
	}
	return out, rows.Err()
}
