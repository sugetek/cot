-- Whether an automation's runs may add to its memory. Runs that start on an
-- event act on what others wrote, so there the owner has to turn it on.
ALTER TABLE automations ADD COLUMN learns BOOLEAN NOT NULL DEFAULT FALSE;
UPDATE automations SET learns = TRUE WHERE trigger = 'schedule';
-- '' for what was undone in the user's own memory.
ALTER TABLE forgotten_memories ADD COLUMN automation_id TEXT COLLATE "C" NOT NULL DEFAULT '';
-- What earlier runs said was not written with learning in mind.
UPDATE sessions SET learned_after = coalesce((SELECT max(v.id) FROM session_events v WHERE v.session_id = sessions.id), 0) WHERE memory_read_only;
