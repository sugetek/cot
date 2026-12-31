-- The schema of migrations/0001 to 0028, for Postgres. From 0029 on, each
-- change is a file of the same name in both directories.
--
-- Text sorts by bytes, as in SQLite, whatever the database's locale is: times
-- are stored as text and compared.

CREATE TABLE users (
    id                    TEXT COLLATE "C" PRIMARY KEY,
    tailscale_login       TEXT COLLATE "C" UNIQUE,
    unix_uid              BIGINT UNIQUE,
    display_name          TEXT COLLATE "C" NOT NULL DEFAULT '',
    git_name              TEXT COLLATE "C" NOT NULL DEFAULT '',
    git_email             TEXT COLLATE "C" NOT NULL DEFAULT '',
    role                  TEXT COLLATE "C" NOT NULL CHECK (role IN ('admin', 'member')),
    status                TEXT COLLATE "C" NOT NULL CHECK (status IN ('active', 'offboarding', 'removed')),
    max_running_sandboxes BIGINT NOT NULL DEFAULT 4,
    created_at            TEXT COLLATE "C" NOT NULL,
    signin_email          TEXT COLLATE "C",
    fallback_agents       TEXT COLLATE "C" NOT NULL DEFAULT '', -- JSON; '' = none
    fallback_on           BOOLEAN NOT NULL DEFAULT FALSE
);
CREATE UNIQUE INDEX users_signin_email ON users (signin_email) WHERE signin_email IS NOT NULL;

CREATE TABLE runners (
    id            TEXT COLLATE "C" PRIMARY KEY,
    name          TEXT COLLATE "C" NOT NULL UNIQUE,
    mode          TEXT COLLATE "C" NOT NULL CHECK (mode IN ('embedded', 'remote')),
    driver        TEXT COLLATE "C" NOT NULL,
    os            TEXT COLLATE "C" NOT NULL,
    arch          TEXT COLLATE "C" NOT NULL,
    labels_json   TEXT COLLATE "C" NOT NULL DEFAULT '[]',
    status        TEXT COLLATE "C" NOT NULL CHECK (status IN ('online', 'draining', 'offline')),
    capacity_json TEXT COLLATE "C" NOT NULL DEFAULT '{}',
    last_seen_at  TEXT COLLATE "C" NOT NULL,
    created_at    TEXT COLLATE "C" NOT NULL,
    addr          TEXT COLLATE "C" NOT NULL DEFAULT '',
    secret        BYTEA, -- sealed
    users_json    TEXT COLLATE "C" NOT NULL DEFAULT '[]',
    error         TEXT COLLATE "C" NOT NULL DEFAULT ''
);

CREATE TABLE runner_joins (
    token_hash TEXT COLLATE "C" PRIMARY KEY,
    name       TEXT COLLATE "C" NOT NULL UNIQUE,
    users_json TEXT COLLATE "C" NOT NULL DEFAULT '[]',
    created_by TEXT COLLATE "C" NOT NULL,
    expires_at TEXT COLLATE "C" NOT NULL
);

CREATE TABLE environments (
    id              TEXT COLLATE "C" PRIMARY KEY,
    name            TEXT COLLATE "C" NOT NULL UNIQUE,
    setup_script    TEXT COLLATE "C" NOT NULL DEFAULT '',
    setup_timeout   BIGINT NOT NULL DEFAULT 1800,
    startup_script  TEXT COLLATE "C" NOT NULL DEFAULT '',
    startup_timeout BIGINT NOT NULL DEFAULT 300,
    egress_mode     TEXT COLLATE "C" NOT NULL DEFAULT 'open' CHECK (egress_mode IN ('open', 'allowlist')),
    egress_allow    TEXT COLLATE "C" NOT NULL DEFAULT '',
    created_by      TEXT COLLATE "C" NOT NULL DEFAULT '', -- '' for the default environment
    created_at      TEXT COLLATE "C" NOT NULL,
    updated_by      TEXT COLLATE "C" NOT NULL DEFAULT '',
    updated_at      TEXT COLLATE "C" NOT NULL DEFAULT ''
);

CREATE TABLE environment_maintainers (
    environment_id TEXT COLLATE "C" NOT NULL REFERENCES environments(id) ON DELETE CASCADE,
    user_id        TEXT COLLATE "C" NOT NULL REFERENCES users(id),
    PRIMARY KEY (environment_id, user_id)
);

CREATE TABLE environment_builds (
    id             TEXT COLLATE "C" PRIMARY KEY,
    environment_id TEXT COLLATE "C" NOT NULL REFERENCES environments(id) ON DELETE CASCADE,
    runner_id      TEXT COLLATE "C" NOT NULL REFERENCES runners(id) ON DELETE CASCADE,
    key            TEXT COLLATE "C" NOT NULL,
    status         TEXT COLLATE "C" NOT NULL CHECK (status IN ('building', 'ready')),
    driver_ref     TEXT COLLATE "C" NOT NULL UNIQUE,
    snapshot       TEXT COLLATE "C" NOT NULL DEFAULT '',
    agents_json    TEXT COLLATE "C" NOT NULL DEFAULT '{}',
    created_at     TEXT COLLATE "C" NOT NULL,
    last_used_at   TEXT COLLATE "C" NOT NULL
);
CREATE INDEX environment_builds_by_env ON environment_builds (environment_id, runner_id);

CREATE TABLE sandboxes (
    id             TEXT COLLATE "C" PRIMARY KEY,
    environment_id TEXT COLLATE "C" REFERENCES environments(id) ON DELETE SET NULL,
    build_id       TEXT COLLATE "C" REFERENCES environment_builds(id) ON DELETE SET NULL,
    runner_id      TEXT COLLATE "C" NOT NULL REFERENCES runners(id),
    owner_user_id  TEXT COLLATE "C" NOT NULL REFERENCES users(id),
    name           TEXT COLLATE "C" NOT NULL,
    driver_ref     TEXT COLLATE "C" NOT NULL UNIQUE,
    status         TEXT COLLATE "C" NOT NULL CHECK (status IN ('provisioning', 'running', 'stopping', 'stopped', 'unreachable', 'error', 'destroyed')),
    error          TEXT COLLATE "C" NOT NULL DEFAULT '',
    limits_json    TEXT COLLATE "C" NOT NULL DEFAULT '{}',
    created_at     TEXT COLLATE "C" NOT NULL,
    agent_token    TEXT COLLATE "C" NOT NULL DEFAULT '',
    managed        BOOLEAN NOT NULL DEFAULT FALSE,
    work_json      TEXT COLLATE "C" NOT NULL DEFAULT '',
    egress         TEXT COLLATE "C" NOT NULL DEFAULT '',
    folder         TEXT COLLATE "C" NOT NULL DEFAULT '',
    UNIQUE (owner_user_id, name)
);

CREATE TABLE sessions (
    id                  TEXT COLLATE "C" PRIMARY KEY,
    sandbox_id          TEXT COLLATE "C" NOT NULL REFERENCES sandboxes(id) ON DELETE CASCADE,
    owner_user_id       TEXT COLLATE "C" NOT NULL REFERENCES users(id),
    harness_id          TEXT COLLATE "C" NOT NULL,
    title               TEXT COLLATE "C" NOT NULL DEFAULT '',
    cwd                 TEXT COLLATE "C" NOT NULL DEFAULT '',
    status              TEXT COLLATE "C" NOT NULL CHECK (status IN ('starting', 'idle', 'running', 'waiting_permission', 'ended')),
    agent_ref           TEXT COLLATE "C" NOT NULL DEFAULT '',
    agent_acked_seq     BIGINT NOT NULL DEFAULT 0,
    provider_session_id TEXT COLLATE "C" NOT NULL DEFAULT '',
    modes_json          TEXT COLLATE "C" NOT NULL DEFAULT '',
    mode_id             TEXT COLLATE "C" NOT NULL DEFAULT '',
    created_at          TEXT COLLATE "C" NOT NULL,
    updated_at          TEXT COLLATE "C" NOT NULL,
    branch              TEXT COLLATE "C" NOT NULL DEFAULT '',
    config_json         TEXT COLLATE "C" NOT NULL DEFAULT '',
    picks_json          TEXT COLLATE "C" NOT NULL DEFAULT '',
    usage_json          TEXT COLLATE "C" NOT NULL DEFAULT '',
    changes_json        TEXT COLLATE "C" NOT NULL DEFAULT '',
    unread              BOOLEAN NOT NULL DEFAULT FALSE,
    active_at           TEXT COLLATE "C" NOT NULL DEFAULT '',
    step                TEXT COLLATE "C" NOT NULL DEFAULT '',
    brief_after         BIGINT, -- NULL: the agent is up to date
    title_source        TEXT COLLATE "C" NOT NULL DEFAULT 'prompt',
    moved_json          TEXT COLLATE "C" NOT NULL DEFAULT ''
);
CREATE INDEX sessions_by_sandbox ON sessions (sandbox_id, updated_at);

-- id is the stream position clients resume from.
CREATE TABLE session_events (
    id           BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    session_id   TEXT COLLATE "C" NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    agent_ref    TEXT COLLATE "C" NOT NULL DEFAULT '',
    agent_seq    BIGINT,
    ts           TEXT COLLATE "C" NOT NULL,
    kind         TEXT COLLATE "C" NOT NULL,
    payload_json TEXT COLLATE "C" NOT NULL DEFAULT '',
    UNIQUE (session_id, agent_ref, agent_seq)
);
CREATE INDEX session_events_by_session ON session_events (session_id, id);

CREATE TABLE session_repos (
    session_id  TEXT COLLATE "C" NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    path        TEXT COLLATE "C" NOT NULL DEFAULT '',
    position    BIGINT NOT NULL,
    picked      BOOLEAN NOT NULL DEFAULT FALSE,
    url         TEXT COLLATE "C" NOT NULL DEFAULT '',
    base_branch TEXT COLLATE "C" NOT NULL DEFAULT '',
    base_sha    TEXT COLLATE "C" NOT NULL DEFAULT '',
    ready       BOOLEAN NOT NULL DEFAULT FALSE,
    PRIMARY KEY (session_id, position)
);

CREATE TABLE session_agents (
    session_id          TEXT COLLATE "C" NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    harness_id          TEXT COLLATE "C" NOT NULL,
    provider_session_id TEXT COLLATE "C" NOT NULL DEFAULT '',
    mode_id             TEXT COLLATE "C" NOT NULL DEFAULT '',
    picks_json          TEXT COLLATE "C" NOT NULL DEFAULT '',
    seen_event          BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (session_id, harness_id)
);

CREATE TABLE session_queue (
    id          TEXT COLLATE "C" PRIMARY KEY,
    session_id  TEXT COLLATE "C" NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    position    BIGINT NOT NULL,
    text        TEXT COLLATE "C" NOT NULL,
    images_json TEXT COLLATE "C" NOT NULL DEFAULT ''
);
CREATE INDEX session_queue_by_session ON session_queue (session_id, position);

CREATE TABLE session_images (
    id         TEXT COLLATE "C" PRIMARY KEY,
    session_id TEXT COLLATE "C" NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    mime_type  TEXT COLLATE "C" NOT NULL,
    data       BYTEA NOT NULL
);
CREATE INDEX session_images_by_session ON session_images (session_id);

CREATE TABLE session_imports (
    session_id TEXT COLLATE "C" PRIMARY KEY REFERENCES sessions(id) ON DELETE CASCADE,
    dir        TEXT COLLATE "C" NOT NULL DEFAULT '',
    bundle     BYTEA NOT NULL
);

CREATE TABLE harness_options (
    user_id     TEXT COLLATE "C" NOT NULL REFERENCES users(id),
    harness_id  TEXT COLLATE "C" NOT NULL,
    config_json TEXT COLLATE "C" NOT NULL DEFAULT '',
    modes_json  TEXT COLLATE "C" NOT NULL DEFAULT '',
    PRIMARY KEY (user_id, harness_id)
);

CREATE TABLE auth_connections (
    user_id          TEXT COLLATE "C" NOT NULL REFERENCES users(id),
    harness_id       TEXT COLLATE "C" NOT NULL,
    strategy         TEXT COLLATE "C" NOT NULL,
    status           TEXT COLLATE "C" NOT NULL CHECK (status IN ('ok', 'expired', 'error', 'unverified')),
    account_label    TEXT COLLATE "C" NOT NULL DEFAULT '',
    last_verified_at TEXT COLLATE "C" NOT NULL DEFAULT '',
    updated_at       TEXT COLLATE "C" NOT NULL,
    PRIMARY KEY (user_id, harness_id)
);

CREATE TABLE agent_quotas (
    user_id    TEXT COLLATE "C" NOT NULL REFERENCES users(id),
    harness_id TEXT COLLATE "C" NOT NULL,
    pools_json TEXT COLLATE "C" NOT NULL,
    updated_at TEXT COLLATE "C" NOT NULL,
    PRIMARY KEY (user_id, harness_id)
);

CREATE TABLE secrets (
    scope      TEXT COLLATE "C" NOT NULL CHECK (scope IN ('team', 'environment', 'personal')),
    scope_id   TEXT COLLATE "C" NOT NULL DEFAULT '', -- environment or user id
    name       TEXT COLLATE "C" NOT NULL,
    value      BYTEA NOT NULL, -- sealed
    updated_by TEXT COLLATE "C" NOT NULL,
    updated_at TEXT COLLATE "C" NOT NULL,
    hosts      TEXT COLLATE "C" NOT NULL DEFAULT '',
    PRIMARY KEY (scope, scope_id, name)
);
CREATE FUNCTION delete_environment_secrets() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM secrets WHERE scope = 'environment' AND scope_id = OLD.id;
    RETURN NULL;
END $$;
CREATE TRIGGER secrets_of_deleted_environment AFTER DELETE ON environments
    FOR EACH ROW EXECUTE FUNCTION delete_environment_secrets();

CREATE TABLE skills (
    scope       TEXT COLLATE "C" NOT NULL CHECK (scope IN ('global', 'personal')),
    owner_id    TEXT COLLATE "C" NOT NULL DEFAULT '',
    name        TEXT COLLATE "C" NOT NULL,
    description TEXT COLLATE "C" NOT NULL,
    body        TEXT COLLATE "C" NOT NULL,
    updated_by  TEXT COLLATE "C" NOT NULL,
    updated_at  TEXT COLLATE "C" NOT NULL,
    frontmatter TEXT COLLATE "C" NOT NULL DEFAULT '',
    files_json  TEXT COLLATE "C" NOT NULL DEFAULT '[]',
    files       BYTEA,
    PRIMARY KEY (scope, owner_id, name)
);

CREATE TABLE mcp_servers (
    scope      TEXT COLLATE "C" NOT NULL CHECK (scope IN ('global', 'personal')),
    owner_id   TEXT COLLATE "C" NOT NULL DEFAULT '',
    name       TEXT COLLATE "C" NOT NULL,
    spec       TEXT COLLATE "C" NOT NULL,
    updated_by TEXT COLLATE "C" NOT NULL,
    updated_at TEXT COLLATE "C" NOT NULL,
    PRIMARY KEY (scope, owner_id, name)
);

CREATE TABLE automations (
    id             TEXT COLLATE "C" PRIMARY KEY,
    owner_id       TEXT COLLATE "C" NOT NULL,
    name           TEXT COLLATE "C" NOT NULL,
    schedule       TEXT COLLATE "C" NOT NULL,
    timezone       TEXT COLLATE "C" NOT NULL,
    enabled        BOOLEAN NOT NULL DEFAULT TRUE,
    spec           TEXT COLLATE "C" NOT NULL,
    next_run_at    TEXT COLLATE "C" NOT NULL DEFAULT '',
    created_at     TEXT COLLATE "C" NOT NULL,
    updated_at     TEXT COLLATE "C" NOT NULL,
    trigger        TEXT COLLATE "C" NOT NULL DEFAULT 'schedule',
    trigger_config TEXT COLLATE "C" NOT NULL DEFAULT '{}',
    hook_id        TEXT COLLATE "C",
    hook_secrets   BYTEA -- sealed
);
CREATE INDEX automations_owner ON automations (owner_id);
CREATE INDEX automations_due ON automations (next_run_at) WHERE enabled;
CREATE UNIQUE INDEX automations_hook ON automations (hook_id) WHERE hook_id IS NOT NULL;

CREATE TABLE automation_runs (
    id            BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    automation_id TEXT COLLATE "C" NOT NULL REFERENCES automations(id) ON DELETE CASCADE,
    session_id    TEXT COLLATE "C" NOT NULL DEFAULT '',
    trigger       TEXT COLLATE "C" NOT NULL,
    error         TEXT COLLATE "C" NOT NULL DEFAULT '',
    started_at    TEXT COLLATE "C" NOT NULL,
    detail        TEXT COLLATE "C" NOT NULL DEFAULT ''
);
CREATE INDEX automation_runs_automation ON automation_runs (automation_id, id);

CREATE TABLE hook_deliveries (
    automation_id TEXT COLLATE "C" NOT NULL REFERENCES automations(id) ON DELETE CASCADE,
    delivery_id   TEXT COLLATE "C" NOT NULL,
    received_at   TEXT COLLATE "C" NOT NULL,
    PRIMARY KEY (automation_id, delivery_id)
);

CREATE TABLE web_sessions (
    token_hash TEXT COLLATE "C" PRIMARY KEY,
    user_id    TEXT COLLATE "C" NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at TEXT COLLATE "C" NOT NULL,
    expires_at TEXT COLLATE "C" NOT NULL,
    user_agent TEXT COLLATE "C" NOT NULL DEFAULT ''
);
CREATE INDEX web_sessions_user ON web_sessions (user_id);

CREATE TABLE signin_handoffs (
    id           TEXT COLLATE "C" PRIMARY KEY,
    code         TEXT COLLATE "C" NOT NULL,
    secret_hash  TEXT COLLATE "C" NOT NULL,
    user_id      TEXT COLLATE "C" REFERENCES users(id) ON DELETE CASCADE,
    confirm_hash TEXT COLLATE "C" NOT NULL DEFAULT '',
    confirmed    BOOLEAN NOT NULL DEFAULT FALSE,
    expires_at   TEXT COLLATE "C" NOT NULL
);

-- Only a local cotd uses it, and that one keeps SQLite.
CREATE TABLE cloud_link (
    id     BIGINT PRIMARY KEY CHECK (id = 1),
    url    TEXT COLLATE "C" NOT NULL,
    cookie BYTEA
);

CREATE TABLE audit_events (
    id            BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    ts            TEXT COLLATE "C" NOT NULL,
    actor_user_id TEXT COLLATE "C" NOT NULL,
    action        TEXT COLLATE "C" NOT NULL,
    resource_type TEXT COLLATE "C" NOT NULL,
    resource_id   TEXT COLLATE "C" NOT NULL,
    details_json  TEXT COLLATE "C" NOT NULL DEFAULT ''
);
CREATE FUNCTION audit_events_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'audit_events is append-only';
END $$;
CREATE TRIGGER audit_events_no_change BEFORE UPDATE OR DELETE OR TRUNCATE ON audit_events
    FOR EACH STATEMENT EXECUTE FUNCTION audit_events_append_only();
