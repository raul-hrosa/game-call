-- Caixa de saída e registro bruto: todo evento aceito entra aqui antes do 200.
CREATE TABLE events_raw (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    source          TEXT    NOT NULL,            -- 'livekit' ou 'browser'
    dedup_key       TEXT    NOT NULL UNIQUE,
    type            TEXT    NOT NULL,
    identity        TEXT    NOT NULL,
    participant_sid TEXT    NOT NULL DEFAULT '',
    occurred_at     INTEGER NOT NULL,            -- ms Unix
    received_at     INTEGER NOT NULL,            -- ms Unix
    payload         TEXT    NOT NULL DEFAULT '{}',
    processed_at    INTEGER,                     -- NULL até o worker concluir
    attempts        INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX idx_events_raw_processed ON events_raw(processed_at);

CREATE TABLE sessions (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    identity        TEXT    NOT NULL,
    name            TEXT    NOT NULL,
    participant_sid TEXT    NOT NULL UNIQUE,
    joined_at       INTEGER NOT NULL,
    left_at         INTEGER,                     -- NULL = aberta
    end_reason      TEXT    NOT NULL DEFAULT ''  -- left, aborted, timeout
);
CREATE INDEX idx_sessions_open ON sessions(identity, left_at);

CREATE TABLE session_events (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    session_id  INTEGER REFERENCES sessions(id) ON DELETE CASCADE,  -- NULL = órfão
    type        TEXT    NOT NULL,
    occurred_at INTEGER NOT NULL,
    detail      TEXT    NOT NULL DEFAULT '{}'
);
CREATE INDEX idx_session_events_session ON session_events(session_id, occurred_at);
