-- Organization-wide GitHub App configuration (singleton row id = 1).
CREATE TABLE github_app (
    id              INTEGER PRIMARY KEY CHECK (id = 1),
    app_id          INTEGER NOT NULL,
    app_slug        TEXT NOT NULL DEFAULT '',
    app_name        TEXT NOT NULL DEFAULT '',
    html_url        TEXT NOT NULL DEFAULT '',
    account_login   TEXT NOT NULL DEFAULT '',
    account_type    TEXT NOT NULL DEFAULT '',
    installation_id INTEGER NOT NULL DEFAULT 0,
    bot_user_id     INTEGER NOT NULL DEFAULT 0,
    private_key     BLOB NOT NULL,
    webhook_secret  BLOB,
    updated_by      TEXT NOT NULL DEFAULT '',
    updated_at      TEXT NOT NULL DEFAULT ''
);
