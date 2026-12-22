-- Salas criadas pelo administrador. O slug é também o nome da sala no LiveKit.
CREATE TABLE rooms (
    slug             TEXT    PRIMARY KEY,
    name             TEXT    NOT NULL,
    password_hash    TEXT    NOT NULL,
    max_participants INTEGER NOT NULL DEFAULT 0,  -- 0 = sem limite
    open             INTEGER NOT NULL DEFAULT 1,  -- 0 = ninguém novo entra
    created_at       INTEGER NOT NULL             -- ms Unix
);

-- A sala de cada sessão (vazio nas sessões anteriores às salas).
ALTER TABLE sessions ADD COLUMN room TEXT NOT NULL DEFAULT '';
