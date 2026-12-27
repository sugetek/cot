-- Where a session's title comes from: 'prompt' (the first message), 'agent' or
-- 'user' (also an automation's name). Only a title from the prompt gives way
-- to the agent's. Existing sessions keep the names people know them by.
ALTER TABLE sessions ADD COLUMN title_source TEXT NOT NULL DEFAULT 'prompt';
UPDATE sessions SET title_source = 'user' WHERE title != '';
