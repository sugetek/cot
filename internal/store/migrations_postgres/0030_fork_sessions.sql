-- The session that a session was forked from; '' for others. It may be deleted.
ALTER TABLE sessions ADD COLUMN forked_from TEXT COLLATE "C" NOT NULL DEFAULT '';
-- A fork's files are older than its sandbox: unpushed commits since then are
-- its work too. '' = since the sandbox was made.
ALTER TABLE sandboxes ADD COLUMN files_since TEXT COLLATE "C" NOT NULL DEFAULT '';
