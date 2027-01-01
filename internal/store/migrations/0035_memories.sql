-- What Cot remembers between sessions, which agents get with the first message
-- of a new one: one text per tier. Tiers are merged: the global one is for
-- everyone, a user's for all their sessions, an automation's for its runs.
-- Only users have one so far.
CREATE TABLE memories (
    tier          TEXT NOT NULL CHECK (tier IN ('global', 'user', 'automation')),
    owner_id      TEXT NOT NULL DEFAULT '', -- '' for the global one
    automation_id TEXT NOT NULL DEFAULT '', -- for that of an automation
    text          TEXT NOT NULL,
    updated_at    TEXT NOT NULL,
    PRIMARY KEY (tier, owner_id, automation_id)
);

-- What Cot learned and the user undid, for a while, so that it does not come
-- back.
CREATE TABLE forgotten_memories (
    owner_id   TEXT NOT NULL,
    text       TEXT NOT NULL,
    deleted_at TEXT NOT NULL
);
CREATE INDEX forgotten_memories_by_owner ON forgotten_memories (owner_id);

ALTER TABLE users ADD COLUMN memory_off INTEGER NOT NULL DEFAULT 0;
ALTER TABLE users ADD COLUMN learning_off INTEGER NOT NULL DEFAULT 0;
-- The session's agent began a conversation and has not got the memory yet.
ALTER TABLE sessions ADD COLUMN memory_due INTEGER NOT NULL DEFAULT 0;
-- An automation started the session, or the one it was forked from: its agent
-- may act on a stranger's words, so it never changes the memory.
ALTER TABLE sessions ADD COLUMN memory_read_only INTEGER NOT NULL DEFAULT 0;
UPDATE sessions SET memory_read_only = 1 WHERE id IN (SELECT session_id FROM automation_runs);
ALTER TABLE sessions ADD COLUMN no_learning INTEGER NOT NULL DEFAULT 0;
-- The last event that Cot learned from. What is there already was not written
-- with learning in mind.
ALTER TABLE sessions ADD COLUMN learned_after INTEGER NOT NULL DEFAULT 0;
UPDATE sessions SET learned_after = coalesce((SELECT max(v.id) FROM session_events v WHERE v.session_id = sessions.id), 0);
