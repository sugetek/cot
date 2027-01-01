-- Files attached to messages, other than images. Messages have their id, name and size.
CREATE TABLE session_attachments (
    id         TEXT COLLATE "C" PRIMARY KEY,
    session_id TEXT COLLATE "C" NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    name       TEXT COLLATE "C" NOT NULL,
    data       BYTEA NOT NULL
);
CREATE INDEX session_attachments_by_session ON session_attachments (session_id);
ALTER TABLE session_queue ADD COLUMN files_json TEXT COLLATE "C" NOT NULL DEFAULT '';
