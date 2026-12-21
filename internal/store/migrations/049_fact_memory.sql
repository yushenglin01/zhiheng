SET LOCAL lock_timeout='5s';
ALTER TABLE ai_runs ADD COLUMN fact_refs text NOT NULL DEFAULT '',ADD COLUMN fact_count smallint NOT NULL DEFAULT 0;

CREATE TABLE ai_fact_options (
 owner_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE, agent_id bigint NOT NULL REFERENCES ai_agents(id) ON DELETE CASCADE,
 skill_id bigint NOT NULL REFERENCES ai_skills(id) ON DELETE CASCADE, revision bigint NOT NULL DEFAULT 1,
 actor_revision bigint NOT NULL, recall boolean NOT NULL DEFAULT false, daily boolean NOT NULL DEFAULT false,
 backend text NOT NULL DEFAULT '', stamp text NOT NULL DEFAULT '', updated_at timestamptz NOT NULL DEFAULT now(),
 next_review timestamptz, last_review timestamptz, result text NOT NULL DEFAULT '',
 PRIMARY KEY(owner_id,agent_id,skill_id)
);
CREATE INDEX ai_fact_due ON ai_fact_options(next_review) WHERE daily;
CREATE TABLE ai_facts (
 id bigserial PRIMARY KEY, owner_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 agent_id bigint NOT NULL REFERENCES ai_agents(id) ON DELETE CASCADE,
 skill_id bigint NOT NULL REFERENCES ai_skills(id) ON DELETE CASCADE,
 revision bigint NOT NULL DEFAULT 1, confidence integer NOT NULL DEFAULT 70 CHECK (confidence BETWEEN 0 AND 100),
 layer text NOT NULL CHECK (layer IN ('profile','fact','daily','workflow')),
 file text NOT NULL, section text NOT NULL, label text NOT NULL, body text NOT NULL CHECK(length(body) BETWEEN 1 AND 180),
 state text NOT NULL CHECK(state IN ('proposed','active','replaced','dismissed')),
 source_id bigint, journal_id bigint, prior_id bigint NOT NULL DEFAULT 0, prior_revision bigint NOT NULL DEFAULT 0,
 created_at timestamptz NOT NULL DEFAULT now(),updated_at timestamptz NOT NULL DEFAULT now(),
 CHECK ((journal_id IS NOT NULL)=(layer='workflow'))
);
CREATE UNIQUE INDEX ai_facts_current ON ai_facts(owner_id,agent_id,skill_id,layer,file,section,label) WHERE state='active';
CREATE INDEX ai_fact_scope ON ai_facts(owner_id,agent_id,skill_id,state,updated_at DESC);
CREATE INDEX ai_fact_origins ON ai_facts(source_id) WHERE source_id IS NOT NULL;
CREATE TABLE ai_fact_copies(
 fact_id bigint PRIMARY KEY, owner_id bigint NOT NULL, agent_id bigint NOT NULL, skill_id bigint NOT NULL,
 backend text NOT NULL, stamp text NOT NULL, subject text NOT NULL, external_id text NOT NULL, tag text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(), UNIQUE(backend,stamp,external_id)
);
CREATE INDEX ai_fact_copy_owner ON ai_fact_copies(owner_id,agent_id,skill_id);
