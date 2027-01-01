-- Why a session did not start, or its last turn failed; '' once it works again.
ALTER TABLE sessions ADD COLUMN failure TEXT NOT NULL DEFAULT '';
