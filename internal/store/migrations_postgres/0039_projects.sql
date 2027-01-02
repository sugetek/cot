-- A project is a goal that several sessions work on: a conversation that
-- starts and follows them (the coordinator), and its threads. It gives them
-- instructions, a memory and files.
CREATE TABLE projects (
    id           TEXT COLLATE "C" PRIMARY KEY,
    owner_id     TEXT COLLATE "C" NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name         TEXT COLLATE "C" NOT NULL,
    goal         TEXT COLLATE "C" NOT NULL DEFAULT '',
    instructions TEXT COLLATE "C" NOT NULL DEFAULT '',
    spec         TEXT COLLATE "C" NOT NULL, -- JSON: environment, repositories, and the agents
    ask_first    BOOLEAN NOT NULL DEFAULT FALSE, -- threads wait until the user starts them
    state        TEXT COLLATE "C" NOT NULL DEFAULT 'active', -- active|paused|archived
    session_id   TEXT COLLATE "C" NOT NULL DEFAULT '', -- of its conversation; that may be deleted
    created_at   TEXT COLLATE "C" NOT NULL,
    updated_at   TEXT COLLATE "C" NOT NULL
);
CREATE INDEX projects_by_owner ON projects (owner_id);

-- Who else works in it. Its sessions stay the owner's, and run as them.
CREATE TABLE project_members (
    project_id TEXT COLLATE "C" NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    user_id    TEXT COLLATE "C" NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    added_at   TEXT COLLATE "C" NOT NULL,
    PRIMARY KEY (project_id, user_id)
);
CREATE INDEX project_members_by_user ON project_members (user_id);

-- '' for a session in no project. The session outlives the project, and is
-- then listed like any other.
ALTER TABLE sessions ADD COLUMN project_id TEXT COLLATE "C" NOT NULL DEFAULT '';
ALTER TABLE sessions ADD COLUMN project_role TEXT COLLATE "C" NOT NULL DEFAULT ''; -- thread|coordinator
ALTER TABLE sessions ADD COLUMN needs TEXT COLLATE "C" NOT NULL DEFAULT ''; -- what a thread asks the user
ALTER TABLE sessions ADD COLUMN done_at TEXT COLLATE "C" NOT NULL DEFAULT ''; -- when its work was finished for good
CREATE INDEX sessions_by_project ON sessions (project_id);

-- Threads that did not start yet.
CREATE TABLE project_starts (
    id         TEXT COLLATE "C" PRIMARY KEY,
    project_id TEXT COLLATE "C" NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    state      TEXT COLLATE "C" NOT NULL, -- suggested: until the user starts it; waiting: until there is room
    title      TEXT COLLATE "C" NOT NULL,
    task       TEXT COLLATE "C" NOT NULL,
    spec       TEXT COLLATE "C" NOT NULL, -- JSON: what differs from the project's
    why        TEXT COLLATE "C" NOT NULL DEFAULT '', -- what it waits for
    created_at TEXT COLLATE "C" NOT NULL
);
CREATE INDEX project_starts_by_project ON project_starts (project_id);

-- What the coordinator has to be told about threads, until it was.
CREATE TABLE project_updates (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    project_id TEXT COLLATE "C" NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    session_id TEXT COLLATE "C" NOT NULL DEFAULT '', -- '' if the thread did not start
    title      TEXT COLLATE "C" NOT NULL,
    kind       TEXT COLLATE "C" NOT NULL, -- finished|failed|asks|pr
    text       TEXT COLLATE "C" NOT NULL,
    by_user    BOOLEAN NOT NULL DEFAULT FALSE, -- the user wrote to the thread themselves
    created_at TEXT COLLATE "C" NOT NULL
);
CREATE INDEX project_updates_by_project ON project_updates (project_id, id);

-- Files that all threads of a project get.
CREATE TABLE project_files (
    id         TEXT COLLATE "C" PRIMARY KEY,
    project_id TEXT COLLATE "C" NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name       TEXT COLLATE "C" NOT NULL,
    session_id TEXT COLLATE "C" NOT NULL DEFAULT '', -- the thread it came from; '' for the user
    data       BYTEA NOT NULL,
    updated_at TEXT COLLATE "C" NOT NULL,
    UNIQUE (project_id, name)
);

-- Memories of projects. scope_id is the automation or the project.
ALTER TABLE memories RENAME COLUMN automation_id TO scope_id;
ALTER TABLE memories DROP CONSTRAINT memories_tier_check;
ALTER TABLE memories ADD CONSTRAINT memories_tier_check CHECK (tier IN ('global', 'user', 'project', 'automation'));
ALTER TABLE forgotten_memories RENAME COLUMN automation_id TO scope_id;

-- What sent a message: '' for a user. In a shared project, author says which.
ALTER TABLE session_queue ADD COLUMN sender TEXT COLLATE "C" NOT NULL DEFAULT '';
ALTER TABLE session_queue ADD COLUMN author TEXT COLLATE "C" NOT NULL DEFAULT '';

-- The project in which an agent proposed it; '' for others. It is the owner's
-- like any other, but a shared project sees only its own.
ALTER TABLE automations ADD COLUMN project_id TEXT COLLATE "C" NOT NULL DEFAULT '';
