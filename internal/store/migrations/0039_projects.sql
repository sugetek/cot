-- A project is a goal that several sessions work on: a conversation that
-- starts and follows them (the coordinator), and its threads. It gives them
-- instructions, a memory and files.
CREATE TABLE projects (
    id           TEXT PRIMARY KEY,
    owner_id     TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name         TEXT NOT NULL,
    goal         TEXT NOT NULL DEFAULT '',
    instructions TEXT NOT NULL DEFAULT '',
    spec         TEXT NOT NULL, -- JSON: environment, repositories, and the agents
    ask_first    INTEGER NOT NULL DEFAULT 0, -- threads wait until the user starts them
    state        TEXT NOT NULL DEFAULT 'active', -- active|paused|archived
    session_id   TEXT NOT NULL DEFAULT '', -- of its conversation; that may be deleted
    created_at   TEXT NOT NULL,
    updated_at   TEXT NOT NULL
);
CREATE INDEX projects_by_owner ON projects (owner_id);

-- Who else works in it. Its sessions stay the owner's, and run as them.
CREATE TABLE project_members (
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    added_at   TEXT NOT NULL,
    PRIMARY KEY (project_id, user_id)
);
CREATE INDEX project_members_by_user ON project_members (user_id);

-- '' for a session in no project. The session outlives the project, and is
-- then listed like any other.
ALTER TABLE sessions ADD COLUMN project_id TEXT NOT NULL DEFAULT '';
ALTER TABLE sessions ADD COLUMN project_role TEXT NOT NULL DEFAULT ''; -- thread|coordinator
ALTER TABLE sessions ADD COLUMN needs TEXT NOT NULL DEFAULT ''; -- what a thread asks the user
ALTER TABLE sessions ADD COLUMN done_at TEXT NOT NULL DEFAULT ''; -- when its work was finished for good
CREATE INDEX sessions_by_project ON sessions (project_id);

-- Threads that did not start yet.
CREATE TABLE project_starts (
    id         TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    state      TEXT NOT NULL, -- suggested: until the user starts it; waiting: until there is room
    title      TEXT NOT NULL,
    task       TEXT NOT NULL,
    spec       TEXT NOT NULL, -- JSON: what differs from the project's
    why        TEXT NOT NULL DEFAULT '', -- what it waits for
    created_at TEXT NOT NULL
);
CREATE INDEX project_starts_by_project ON project_starts (project_id);

-- What the coordinator has to be told about threads, until it was.
CREATE TABLE project_updates (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    session_id TEXT NOT NULL DEFAULT '', -- '' if the thread did not start
    title      TEXT NOT NULL,
    kind       TEXT NOT NULL, -- finished|failed|asks|pr
    text       TEXT NOT NULL,
    by_user    INTEGER NOT NULL DEFAULT 0, -- the user wrote to the thread themselves
    created_at TEXT NOT NULL
);
CREATE INDEX project_updates_by_project ON project_updates (project_id, id);

-- Files that all threads of a project get.
CREATE TABLE project_files (
    id         TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name       TEXT NOT NULL,
    session_id TEXT NOT NULL DEFAULT '', -- the thread it came from; '' for the user
    data       BLOB NOT NULL,
    updated_at TEXT NOT NULL,
    UNIQUE (project_id, name)
);

-- Memories of projects. scope_id is the automation or the project.
CREATE TABLE memories_new (
    tier       TEXT NOT NULL CHECK (tier IN ('global', 'user', 'project', 'automation')),
    owner_id   TEXT NOT NULL DEFAULT '', -- '' for the global one
    scope_id   TEXT NOT NULL DEFAULT '', -- '' for the global one and a user's own
    text       TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    PRIMARY KEY (tier, owner_id, scope_id)
);
INSERT INTO memories_new (tier, owner_id, scope_id, text, updated_at) SELECT tier, owner_id, automation_id, text, updated_at FROM memories;
DROP TABLE memories;
ALTER TABLE memories_new RENAME TO memories;
ALTER TABLE forgotten_memories RENAME COLUMN automation_id TO scope_id;

-- What sent a message: '' for a user. In a shared project, author says which.
ALTER TABLE session_queue ADD COLUMN sender TEXT NOT NULL DEFAULT '';
ALTER TABLE session_queue ADD COLUMN author TEXT NOT NULL DEFAULT '';

-- The project in which an agent proposed it; '' for others. It is the owner's
-- like any other, but a shared project sees only its own.
ALTER TABLE automations ADD COLUMN project_id TEXT NOT NULL DEFAULT '';
