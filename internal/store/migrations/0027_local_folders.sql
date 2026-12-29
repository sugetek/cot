-- The folder on this machine that a local session works in; '' for a session
-- in a sandbox. Cot never deletes it.
ALTER TABLE sandboxes ADD COLUMN folder TEXT NOT NULL DEFAULT '';
