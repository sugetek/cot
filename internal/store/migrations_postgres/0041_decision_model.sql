-- Who judges requests in Auto mode is one choice for everyone now. It uses the
-- key of the admin who made it.
CREATE TABLE decision_model (
    id       BIGINT PRIMARY KEY CHECK (id = 1), -- there is one
    provider TEXT COLLATE "C" NOT NULL,
    set_by   TEXT COLLATE "C" NOT NULL REFERENCES users(id) ON DELETE CASCADE
);
-- The choice of someone who uses Cot alone stays. Others chose for themselves,
-- not to pay for everyone.
INSERT INTO decision_model (id, provider, set_by)
    SELECT 1, auto_provider, id FROM users WHERE auto_provider <> '' AND role = 'admin' AND status = 'active'
    AND (SELECT count(*) FROM users WHERE status = 'active' AND id <> 'root') = 1;
ALTER TABLE users DROP COLUMN auto_provider;
