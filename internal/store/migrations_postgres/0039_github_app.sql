-- Organization-wide GitHub App configuration (singleton row id = 1).
CREATE TABLE github_app (
    id              BIGINT PRIMARY KEY CHECK (id = 1),
    app_id          BIGINT NOT NULL,
    app_slug        TEXT COLLATE "C" NOT NULL DEFAULT '',
    app_name        TEXT COLLATE "C" NOT NULL DEFAULT '',
    html_url        TEXT COLLATE "C" NOT NULL DEFAULT '',
    account_login   TEXT COLLATE "C" NOT NULL DEFAULT '',
    account_type    TEXT COLLATE "C" NOT NULL DEFAULT '',
    installation_id BIGINT NOT NULL DEFAULT 0,
    bot_user_id     BIGINT NOT NULL DEFAULT 0,
    private_key     BYTEA NOT NULL,
    webhook_secret  BYTEA,
    updated_by      TEXT COLLATE "C" NOT NULL DEFAULT '',
    updated_at      TEXT COLLATE "C" NOT NULL DEFAULT ''
);
