-- Browsers that show alerts while Cot is closed.
CREATE TABLE push_subscriptions (
    endpoint   TEXT PRIMARY KEY, -- a secret address at the browser's push service
    user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    p256dh     TEXT NOT NULL,
    auth       TEXT NOT NULL,
    needs_only INTEGER NOT NULL DEFAULT 0, -- only sessions that wait for the user
    seen_at    TEXT NOT NULL -- when Cot was last opened there
);
CREATE INDEX push_subscriptions_user ON push_subscriptions (user_id);

-- The key that alerts are signed with: one row.
CREATE TABLE push_key (
    id     INTEGER PRIMARY KEY CHECK (id = 1),
    sealed BLOB NOT NULL
);
