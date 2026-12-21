-- Drafts stay private. Published versions are append-only. All existing
-- ai_runs stay independently runnable and retain their original identities.
SET LOCAL lock_timeout = '5s';
CREATE TABLE ai_flows (
 id bigserial PRIMARY KEY, owner_id bigint NOT NULL REFERENCES users(id),
 revision bigint NOT NULL DEFAULT 1, version bigint NOT NULL DEFAULT 0,
 dirty boolean NOT NULL DEFAULT true, enabled boolean NOT NULL DEFAULT false,
 draft jsonb NOT NULL CHECK(jsonb_typeof(draft)='object'),
 hook_hash varchar(64) NOT NULL DEFAULT '',
 next_at timestamptz, issue varchar(300) NOT NULL DEFAULT '',
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX flow_owners ON ai_flows(owner_id,id DESC);
CREATE INDEX flow_due ON ai_flows(next_at) WHERE enabled AND next_at IS NOT NULL;
CREATE TABLE ai_flow_versions (
 flow_id bigint NOT NULL REFERENCES ai_flows(id) ON DELETE RESTRICT,
 version bigint NOT NULL CHECK(version>0), user_revision bigint NOT NULL,
 spec jsonb NOT NULL CHECK(jsonb_typeof(spec)='object'),
 stamps jsonb NOT NULL CHECK(jsonb_typeof(stamps)='object'),
 recipients jsonb NOT NULL CHECK(jsonb_typeof(recipients)='object'),
 created_at timestamptz NOT NULL DEFAULT now(), PRIMARY KEY(flow_id,version)
);
CREATE TABLE ai_flow_runs (
 id bigserial PRIMARY KEY, flow_id bigint NOT NULL, version bigint NOT NULL,
 owner_id bigint NOT NULL REFERENCES users(id), user_revision bigint NOT NULL,
 origin_id bigint REFERENCES ai_flow_runs(id),
 title varchar(48) NOT NULL, run_key varchar(96) NOT NULL, trigger_kind varchar(16) NOT NULL,
 state varchar(24) NOT NULL CHECK(state IN ('queued','running','review','delivering','succeeded','failed','denied','cancelled','rejected','expired')),
 progress jsonb NOT NULL CHECK(jsonb_typeof(progress)='object'), detail varchar(300) NOT NULL DEFAULT '',
 review_by bigint REFERENCES users(id), reviewer_revision bigint, reviewed_at timestamptz, reason varchar(240) NOT NULL DEFAULT '',
 request_id varchar(80) NOT NULL, next_check timestamptz, ended_at timestamptz,
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
 FOREIGN KEY(flow_id,version) REFERENCES ai_flow_versions(flow_id,version),
 UNIQUE(flow_id,run_key), UNIQUE(origin_id,owner_id),
 CHECK((trigger_kind='inbox')=(origin_id IS NOT NULL))
);
CREATE INDEX flow_check ON ai_flow_runs(next_check,id) WHERE next_check IS NOT NULL;
CREATE INDEX flow_my_runs ON ai_flow_runs(owner_id,user_revision,id DESC);
CREATE INDEX flow_review ON ai_flow_runs(id) WHERE state='review';
ALTER TABLE ai_runs
 ADD COLUMN flow_run_id bigint REFERENCES ai_flow_runs(id),
 ADD COLUMN flow_step varchar(32) NOT NULL DEFAULT '',
 ADD COLUMN flow_wait boolean NOT NULL DEFAULT false,
 ADD COLUMN flow_receive boolean NOT NULL DEFAULT false,
 ADD COLUMN flow_recovered boolean NOT NULL DEFAULT false;
CREATE UNIQUE INDEX flow_jobs ON ai_runs(flow_run_id,flow_step) WHERE flow_run_id IS NOT NULL;
INSERT INTO access_menus(page,parent_id,name,sort)
 SELECT 'workflows',parent_id,'工作流',15 FROM access_menus WHERE page='agents';
