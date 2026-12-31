-- The session that a mention in a Slack thread started, so that the next
-- mention there goes on with it.
CREATE TABLE slack_threads (
  automation_id TEXT NOT NULL REFERENCES automations (id) ON DELETE CASCADE,
  channel       TEXT NOT NULL,
  thread_ts     TEXT NOT NULL, -- of the thread's first message
  session_id    TEXT NOT NULL REFERENCES sessions (id) ON DELETE CASCADE,
  PRIMARY KEY (automation_id, channel, thread_ts)
);
CREATE INDEX slack_threads_session ON slack_threads (session_id);
