-- Browsers that show alerts while Cot is closed.
CREATE TABLE push_subscriptions (
    endpoint   TEXT COLLATE "C" PRIMARY KEY, -- a secret address at the browser's push service
    user_id    TEXT COLLATE "C" NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    p256dh     TEXT COLLATE "C" NOT NULL,
    auth       TEXT COLLATE "C" NOT NULL,
    needs_only BOOLEAN NOT NULL DEFAULT FALSE, -- only sessions that wait for the user
    seen_at    TEXT COLLATE "C" NOT NULL -- when Cot was last opened there
);
CREATE INDEX push_subscriptions_user ON push_subscriptions (user_id);

-- The key that alerts are signed with: one row.
CREATE TABLE push_key (
    id     BIGINT PRIMARY KEY CHECK (id = 1),
    sealed BYTEA NOT NULL
);
