SET LOCAL lock_timeout = '5s';
ALTER TABLE ai_skills ADD COLUMN bundle jsonb NOT NULL DEFAULT '{}' CHECK(jsonb_typeof(bundle)='object');
ALTER TABLE ai_skill_versions ADD COLUMN bundle jsonb NOT NULL DEFAULT '{}' CHECK(jsonb_typeof(bundle)='object');
CREATE OR REPLACE FUNCTION version_skill() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 INSERT INTO ai_skill_versions(skill_id,revision,name,note,template,prompt,active,bundle)
 VALUES(NEW.id,NEW.revision,NEW.name,NEW.note,NEW.template,NEW.prompt,NEW.active,NEW.bundle);
 RETURN NEW;
END $$;
CREATE TABLE ai_market (
 id bigserial PRIMARY KEY, publisher_id bigint NOT NULL REFERENCES users(id),
 source_id bigint REFERENCES ai_skills(id) ON DELETE SET NULL,
 source_revision bigint NOT NULL, snapshot jsonb NOT NULL CHECK(jsonb_typeof(snapshot)='object'),
 digest varchar(64) NOT NULL, created_at timestamptz NOT NULL DEFAULT now(),
 withdrawn_at timestamptz, installs integer NOT NULL DEFAULT 0
);
CREATE UNIQUE INDEX ai_market_one ON ai_market(source_id,source_revision) WHERE withdrawn_at IS NULL;
CREATE TABLE ai_lessons (
 id bigserial PRIMARY KEY, skill_id bigint NOT NULL REFERENCES ai_skills(id) ON DELETE CASCADE,
 owner_id bigint NOT NULL REFERENCES users(id), run_id bigint NOT NULL REFERENCES ai_runs(id),
 agent_id bigint NOT NULL, kind varchar(12) NOT NULL, content varchar(500) NOT NULL,
 example varchar(500) NOT NULL DEFAULT '', replacement varchar(500) NOT NULL DEFAULT '',
 state varchar(12) NOT NULL CHECK(state IN ('pending','accepted','rejected','revoked')),
 reviewer bigint REFERENCES users(id), reason varchar(240) NOT NULL DEFAULT '',
 revision bigint NOT NULL DEFAULT 1, created_at timestamptz NOT NULL DEFAULT now(),updated_at timestamptz NOT NULL DEFAULT now(),
 CHECK(reviewer IS NULL OR reviewer <> owner_id OR state='revoked')
);
CREATE INDEX ai_lessons_skill ON ai_lessons(skill_id,state,id);
CREATE UNIQUE INDEX ai_lessons_pending ON ai_lessons(owner_id,run_id) WHERE state='pending';
CREATE UNIQUE INDEX ai_lessons_example ON ai_lessons(skill_id,example) WHERE state='accepted' AND example<>'';
