-- Why a session did not start, or its last turn failed; '' once it works again.
ALTER TABLE sessions ADD COLUMN failure TEXT COLLATE "C" NOT NULL DEFAULT '';
