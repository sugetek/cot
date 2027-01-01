-- Files attached to messages, other than images. Messages have their id, name and size.
CREATE TABLE session_attachments (
    id         TEXT PRIMARY KEY,
    session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    name       TEXT NOT NULL,
    data       BLOB NOT NULL
);
CREATE INDEX session_attachments_by_session ON session_attachments (session_id);
ALTER TABLE session_queue ADD COLUMN files_json TEXT NOT NULL DEFAULT '';
