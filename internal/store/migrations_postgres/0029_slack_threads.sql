-- The session that a mention in a Slack thread started, so that the next
-- mention there goes on with it.
CREATE TABLE slack_threads (
  automation_id TEXT COLLATE "C" NOT NULL REFERENCES automations (id) ON DELETE CASCADE,
  channel       TEXT COLLATE "C" NOT NULL,
  thread_ts     TEXT COLLATE "C" NOT NULL, -- of the thread's first message
  session_id    TEXT COLLATE "C" NOT NULL REFERENCES sessions (id) ON DELETE CASCADE,
  PRIMARY KEY (automation_id, channel, thread_ts)
);
CREATE INDEX slack_threads_session ON slack_threads (session_id);
