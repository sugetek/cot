-- Pull requests that a session follows: Cot tells it when their checks fail.
CREATE TABLE session_follows (
    session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    repo       TEXT NOT NULL, -- owner/name on GitHub
    number     INTEGER NOT NULL,
    told_sha   TEXT NOT NULL DEFAULT '', -- the last commit whose failed checks the session was told about
    attempts   INTEGER NOT NULL DEFAULT 0, -- failed commits it was told about since the checks last passed
    misses     INTEGER NOT NULL DEFAULT 0, -- lookups or messages in a row that did not work
    PRIMARY KEY (session_id, repo, number)
);
