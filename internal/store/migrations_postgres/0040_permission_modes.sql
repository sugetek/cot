-- Sessions have Cot's own permission modes now (ask, auto, yolo, plan) instead
-- of each agent's. '' starts as ask.
UPDATE sessions SET mode_id = CASE
    WHEN mode_id IN ('ask', 'auto', 'yolo', 'plan') THEN mode_id
    WHEN mode_id = 'agent' AND harness_id = 'codex' THEN 'auto'
    WHEN mode_id IN ('bypassPermissions', 'agent-full-access') THEN 'yolo'
    ELSE 'ask' END WHERE mode_id <> '';
-- The mode is the session's now, whichever agent works in it.
UPDATE session_agents SET mode_id = '';
UPDATE automations SET spec = replace(spec, '"mode_id":"agent"', '"mode_id":"auto"') WHERE spec LIKE '%"harness":"codex"%';
UPDATE automations SET spec = replace(replace(replace(replace(replace(replace(replace(spec,
    '"mode_id":"bypassPermissions"', '"mode_id":"yolo"'),
    '"mode_id":"agent-full-access"', '"mode_id":"yolo"'),
    '"mode_id":"default"', '"mode_id":"ask"'),
    '"mode_id":"acceptEdits"', '"mode_id":"ask"'),
    '"mode_id":"accept-edits"', '"mode_id":"ask"'),
    '"mode_id":"read-only"', '"mode_id":"ask"'),
    '"mode_id":"workspace-write"', '"mode_id":"ask"');
UPDATE projects SET spec = replace(replace(replace(replace(replace(replace(replace(spec,
    '"mode_id":"bypassPermissions"', '"mode_id":"yolo"'),
    '"mode_id":"agent-full-access"', '"mode_id":"yolo"'),
    '"mode_id":"default"', '"mode_id":"ask"'),
    '"mode_id":"acceptEdits"', '"mode_id":"ask"'),
    '"mode_id":"accept-edits"', '"mode_id":"ask"'),
    '"mode_id":"read-only"', '"mode_id":"ask"'),
    '"mode_id":"workspace-write"', '"mode_id":"ask"');
-- Who checks the requests of a user's sessions in Auto mode; '' for nobody,
-- which turns the mode off.
ALTER TABLE users ADD COLUMN auto_provider TEXT COLLATE "C" NOT NULL DEFAULT '';
