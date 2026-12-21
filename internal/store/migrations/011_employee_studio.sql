-- Extra skills are opt-in. Existing employee, model and run identities stay valid.
SET LOCAL lock_timeout = '5s';
ALTER TABLE ai_agents
 ADD COLUMN extra_skills jsonb NOT NULL DEFAULT '[]' CHECK(jsonb_typeof(extra_skills)='array'),
 ADD COLUMN goal varchar(240) NOT NULL DEFAULT '',
 ADD COLUMN persona varchar(120) NOT NULL DEFAULT '';
ALTER TABLE ai_skills ADD COLUMN prompt text NOT NULL DEFAULT '';
ALTER TABLE ai_models
 ADD COLUMN fallbacks jsonb NOT NULL DEFAULT '[]' CHECK(jsonb_typeof(fallbacks)='array');
ALTER TABLE ai_runs
 ADD COLUMN skill_id bigint NOT NULL DEFAULT 0,
 ADD COLUMN phase varchar(64) NOT NULL DEFAULT '',
 ADD COLUMN service_alias varchar(48) NOT NULL DEFAULT '',
 ADD COLUMN switched boolean NOT NULL DEFAULT false;
-- Older records use skill_id=0 and resolve the employee's unchanged default skill.
CREATE TABLE ai_templates (
 id bigserial PRIMARY KEY, name varchar(48) NOT NULL, owner_id bigint NOT NULL REFERENCES users(id),
 source_id bigint REFERENCES ai_agents(id) ON DELETE SET NULL,
 snapshot jsonb NOT NULL CHECK(jsonb_typeof(snapshot)='object'),
 created_at timestamptz NOT NULL DEFAULT now(), UNIQUE(owner_id,name)
);
CREATE INDEX ai_templates_source ON ai_templates(source_id);
CREATE TABLE ai_skill_versions (
 skill_id bigint REFERENCES ai_skills(id) ON DELETE CASCADE,
 revision bigint NOT NULL, name varchar(48) NOT NULL, note varchar(240) NOT NULL, template text NOT NULL, prompt text NOT NULL,
 active boolean NOT NULL, created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(skill_id,revision)
);
INSERT INTO ai_skill_versions(skill_id,revision,name,note,template,prompt,active)
 SELECT id,revision,name,note,template,prompt,active FROM ai_skills;
CREATE FUNCTION version_skill() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 INSERT INTO ai_skill_versions(skill_id,revision,name,note,template,prompt,active)
 VALUES(NEW.id,NEW.revision,NEW.name,NEW.note,NEW.template,NEW.prompt,NEW.active);
 RETURN NEW;
END $$;
CREATE TRIGGER ai_version_skill AFTER INSERT OR UPDATE OF revision ON ai_skills
 FOR EACH ROW EXECUTE FUNCTION version_skill();

-- Operational metrics contain only aliases, counters and timings.
CREATE TABLE ai_usage (
 id bigserial PRIMARY KEY, run_id bigint REFERENCES ai_runs(id) ON DELETE CASCADE,
 agent_id bigint NOT NULL, service varchar(48) NOT NULL, kind varchar(20) NOT NULL,
 state varchar(16) NOT NULL CHECK(state IN ('running','ok','error','cancelled','interrupted')),
 input_tokens bigint, output_tokens bigint, elapsed_ms bigint NOT NULL DEFAULT 0,
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ai_usage_service_day ON ai_usage(service,created_at);
CREATE INDEX ai_usage_agent_day ON ai_usage(agent_id,created_at);
CREATE INDEX ai_usage_run ON ai_usage(run_id);
CREATE INDEX ai_runs_latest ON ai_runs(created_at DESC);
INSERT INTO access_menus(page,parent_id,name,sort)
 SELECT 'runtime',parent_id,'运行监控',70 FROM access_menus WHERE page='agents';
