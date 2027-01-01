-- Cot learns from sessions by itself: what the learning has read so far, and
-- who does not want it.
ALTER TABLE sessions ADD COLUMN learned_after BIGINT NOT NULL DEFAULT 0; -- the last event it read
ALTER TABLE sessions ADD COLUMN no_learning BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE users ADD COLUMN learning_off BOOLEAN NOT NULL DEFAULT FALSE;
-- What is there already was not written with learning in mind.
UPDATE sessions SET learned_after = coalesce((SELECT max(v.id) FROM session_events v WHERE v.session_id = sessions.id), 0);

-- Notes of agents that the user deleted, for a while, so that the learning
-- does not bring them back.
CREATE TABLE forgotten_memories (
    owner_id   TEXT COLLATE "C" NOT NULL,
    project    TEXT COLLATE "C" NOT NULL,
    text       TEXT COLLATE "C" NOT NULL,
    deleted_at TEXT COLLATE "C" NOT NULL
);
CREATE INDEX forgotten_memories_by_owner ON forgotten_memories (owner_id);
