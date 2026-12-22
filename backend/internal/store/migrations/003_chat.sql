-- Mensagens do chat, guardadas para quem entra depois ver a conversa. O msg_id é o
-- id da mensagem no LiveKit: serve para o navegador não mostrar a mesma duas vezes.
CREATE TABLE chat_messages (
    id       INTEGER PRIMARY KEY AUTOINCREMENT,
    msg_id   TEXT    NOT NULL,
    room     TEXT    NOT NULL,
    identity TEXT    NOT NULL,
    name     TEXT    NOT NULL,
    message  TEXT    NOT NULL,
    sent_at  INTEGER NOT NULL,                 -- ms Unix, hora do servidor
    UNIQUE (room, msg_id)
);
CREATE INDEX idx_chat_room_id ON chat_messages(room, id);
CREATE INDEX idx_chat_sent_at ON chat_messages(sent_at);
