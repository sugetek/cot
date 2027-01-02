-- Sessions have Cot's own permission modes now (ask, auto, yolo, plan) instead
-- of each agent's. '' starts as ask.
UPDATE sessions SET mode_id = CASE
    WHEN mode_id IN ('ask', 'auto', 'yolo', 'plan') THEN mode_id
    WHEN mode_id = 'agent' AND harness_id = 'codex' THEN 'auto'
    WHEN mode_id IN ('bypassPermissions', 'agent-full-access') THEN 'yolo'
    ELSE 'ask' END WHERE mode_id <> '';
-- The mode is the session's now, whichever agent works in it.
UPDATE session_agents SET mode_id = '';
-- Without a mode, these two ran in their own auto mode.
UPDATE automations SET spec = replace(replace(spec,
    '"harness":"claude"', '"harness":"claude","mode_id":"auto"'),
    '"harness":"codex"', '"harness":"codex","mode_id":"auto"') WHERE spec NOT LIKE '%"mode_id":%';
UPDATE automations SET spec = replace(spec, '"mode_id":"agent"', '"mode_id":"auto"') WHERE spec LIKE '%"harness":"codex"%';
UPDATE automations SET spec = replace(replace(replace(replace(replace(replace(replace(spec,
    '"mode_id":"bypassPermissions"', '"mode_id":"yolo"'),
    '"mode_id":"agent-full-access"', '"mode_id":"yolo"'),
    '"mode_id":"default"', '"mode_id":"ask"'),
    '"mode_id":"acceptEdits"', '"mode_id":"ask"'),
    '"mode_id":"accept-edits"', '"mode_id":"ask"'),
    '"mode_id":"read-only"', '"mode_id":"ask"'),
    '"mode_id":"workspace-write"', '"mode_id":"ask"');
UPDATE projects SET spec = replace(spec, '"harness":"codex","mode_id":"agent"', '"harness":"codex","mode_id":"auto"');
UPDATE projects SET spec = replace(replace(replace(replace(spec,
    '"harness":"claude"}', '"harness":"claude","mode_id":"auto"}'),
    '"harness":"claude","config"', '"harness":"claude","mode_id":"auto","config"'),
    '"harness":"codex"}', '"harness":"codex","mode_id":"auto"}'),
    '"harness":"codex","config"', '"harness":"codex","mode_id":"auto","config"');
UPDATE projects SET spec = replace(replace(replace(replace(replace(replace(replace(spec,
    '"mode_id":"bypassPermissions"', '"mode_id":"yolo"'),
    '"mode_id":"agent-full-access"', '"mode_id":"yolo"'),
    '"mode_id":"default"', '"mode_id":"ask"'),
    '"mode_id":"acceptEdits"', '"mode_id":"ask"'),
    '"mode_id":"accept-edits"', '"mode_id":"ask"'),
    '"mode_id":"read-only"', '"mode_id":"ask"'),
    '"mode_id":"workspace-write"', '"mode_id":"ask"');
-- Who checks requests in Auto mode for agents that have none of their own; ''
-- for nobody: then they have no Auto mode.
ALTER TABLE users ADD COLUMN auto_provider TEXT COLLATE "C" NOT NULL DEFAULT '';
