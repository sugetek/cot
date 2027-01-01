-- Whether an automation's runs may add to its memory. Runs that start on an
-- event act on what others wrote, so there the owner has to turn it on.
ALTER TABLE automations ADD COLUMN learns INTEGER NOT NULL DEFAULT 0;
UPDATE automations SET learns = 1 WHERE trigger = 'schedule';
-- '' for what was undone in the user's own memory.
ALTER TABLE forgotten_memories ADD COLUMN automation_id TEXT NOT NULL DEFAULT '';
-- What earlier runs said was not written with learning in mind.
UPDATE sessions SET learned_after = coalesce((SELECT max(v.id) FROM session_events v WHERE v.session_id = sessions.id), 0) WHERE memory_read_only = 1;
