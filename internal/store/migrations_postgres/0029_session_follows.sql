-- Pull requests that a session follows: Cot tells it when their checks fail.
CREATE TABLE session_follows (
    session_id TEXT COLLATE "C" NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    repo       TEXT COLLATE "C" NOT NULL, -- owner/name on GitHub
    number     BIGINT NOT NULL,
    told_sha   TEXT COLLATE "C" NOT NULL DEFAULT '', -- the last commit whose failed checks the session was told about
    attempts   BIGINT NOT NULL DEFAULT 0, -- failed commits it was told about since the checks last passed
    misses     BIGINT NOT NULL DEFAULT 0, -- lookups or messages in a row that did not work
    PRIMARY KEY (session_id, repo, number)
);
