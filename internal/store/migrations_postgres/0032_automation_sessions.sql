-- The automation whose run a session is; '' for others. The session outlives
-- the automation, and is then listed like any other.
ALTER TABLE sessions ADD COLUMN automation_id TEXT COLLATE "C" NOT NULL DEFAULT '';
UPDATE sessions SET automation_id = coalesce(
  (SELECT max(r.automation_id) FROM automation_runs r WHERE r.session_id = sessions.id), '');
