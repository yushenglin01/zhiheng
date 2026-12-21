SET LOCAL lock_timeout = '5s';
ALTER TABLE embed_grants ADD COLUMN attachments boolean NOT NULL DEFAULT false,
 ADD COLUMN tools boolean NOT NULL DEFAULT false, ADD COLUMN reviews boolean NOT NULL DEFAULT false,
 ADD CONSTRAINT portal_grant_modes CHECK((NOT reviews OR tools) AND NOT (tools AND attachments));
CREATE INDEX portal_review_queue ON ai_runs(agent_id,skill_id,id DESC)
 WHERE embed_id IS NOT NULL AND kind='tool' AND state='pending';
