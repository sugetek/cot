-- Sessions that move between someone's computer (cotd --local) and a server.
-- moved_json says where a session went on; '' if it did not move.
ALTER TABLE sessions ADD COLUMN moved_json TEXT NOT NULL DEFAULT '';

-- Work that came with a session, until its repository is cloned.
CREATE TABLE session_imports (
    session_id TEXT PRIMARY KEY REFERENCES sessions(id) ON DELETE CASCADE,
    dir        TEXT NOT NULL DEFAULT '', -- where in the repository it works
    bundle     BLOB NOT NULL
);

-- The server that a local cotd sends sessions to.
CREATE TABLE cloud_link (
    id     INTEGER PRIMARY KEY CHECK (id = 1),
    url    TEXT NOT NULL,
    cookie BLOB -- its session cookie, sealed; NULL where the network says who the user is
);
