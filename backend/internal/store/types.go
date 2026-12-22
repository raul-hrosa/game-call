package store

import "time"

// RawEvent é uma linha de events_raw: o evento como foi aceito, antes de virar sessão.
type RawEvent struct {
	ID             int64
	Source         string // "livekit" ou "browser"
	DedupKey       string
	Type           string
	Identity       string
	ParticipantSID string
	OccurredAt     time.Time
	ReceivedAt     time.Time
	Payload        []byte
	ProcessedAt    *time.Time
	Attempts       int
}

// Session é uma entrada de uma pessoa na sala.
type Session struct {
	ID             int64
	Identity       string
	Name           string
	Room           string // slug da sala; vazio nas sessões anteriores às salas
	ParticipantSID string
	JoinedAt       time.Time
	LeftAt         *time.Time // nil = em andamento
	EndReason      string     // "left", "aborted" ou "timeout"; vazio enquanto aberta
	Reconnects     int
	MediaErrors    int
}

// SessionEvent é um fato ocorrido durante uma sessão (SessionID nil = órfão).
type SessionEvent struct {
	ID         int64
	SessionID  *int64
	Type       string
	OccurredAt time.Time
	Detail     []byte
}
