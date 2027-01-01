-- Notes that outlive sessions, which agents get with the first message of a
-- new one. Tiers are merged: global ones are for everyone, a user's for all
-- their sessions, an automation's for its runs. Only users have some so far.
CREATE TABLE memories (
    id            TEXT COLLATE "C" PRIMARY KEY,
    tier          TEXT COLLATE "C" NOT NULL CHECK (tier IN ('global', 'user', 'automation')),
    owner_id      TEXT COLLATE "C" NOT NULL DEFAULT '', -- '' for global ones
    automation_id TEXT COLLATE "C" NOT NULL DEFAULT '', -- for those of an automation
    project       TEXT COLLATE "C" NOT NULL DEFAULT '', -- such as owner/name on GitHub; '' = about the person
    text          TEXT COLLATE "C" NOT NULL,
    session_id    TEXT COLLATE "C" NOT NULL DEFAULT '', -- where an agent noted it; it may be deleted
    created_at    TEXT COLLATE "C" NOT NULL,
    updated_at    TEXT COLLATE "C" NOT NULL
);
CREATE INDEX memories_by_owner ON memories (tier, owner_id);

ALTER TABLE users ADD COLUMN memory_off BOOLEAN NOT NULL DEFAULT FALSE;
-- The session's agent began a conversation and has not got the notes yet.
ALTER TABLE sessions ADD COLUMN memory_due BOOLEAN NOT NULL DEFAULT FALSE;
