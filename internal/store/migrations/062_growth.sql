SET LOCAL lock_timeout = '5s';

-- Reference snapshots, never prompt text. Adding constant defaults is
-- metadata-only on the supported PostgreSQL versions.
ALTER TABLE ai_runs ADD COLUMN growth_refs text NOT NULL DEFAULT '',
 ADD COLUMN shared_count smallint NOT NULL DEFAULT 0,
 ADD COLUMN personal_skill_id bigint NOT NULL DEFAULT 0,
 ADD COLUMN study_id bigint NOT NULL DEFAULT 0;

CREATE TABLE ai_growth_options (
 owner_id bigint PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
 actor_revision bigint NOT NULL, revision bigint NOT NULL DEFAULT 1,
 recall boolean NOT NULL DEFAULT false,
 team_recall boolean NOT NULL DEFAULT false,
 learn boolean NOT NULL DEFAULT false, learn_since timestamptz,
 updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE ai_shared_notes (
 id bigserial PRIMARY KEY, owner_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 scope text NOT NULL CHECK (scope IN ('personal','team','global')),
 team_id bigint REFERENCES ai_teams(id) ON DELETE CASCADE,
 team_revision bigint NOT NULL DEFAULT 0,
 keyword text NOT NULL DEFAULT '' CHECK (length(keyword)<=40),
 body text NOT NULL CHECK (length(body) BETWEEN 1 AND 220),
 revision bigint NOT NULL DEFAULT 1, recalls bigint NOT NULL DEFAULT 0,
 expires_at timestamptz, created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
 CHECK ((scope='team')=(team_id IS NOT NULL))
);
CREATE INDEX ai_shared_personal ON ai_shared_notes(owner_id,updated_at DESC) WHERE scope='personal';
CREATE INDEX ai_shared_teams ON ai_shared_notes(team_id,team_revision,updated_at DESC) WHERE scope='team';
CREATE INDEX ai_shared_global ON ai_shared_notes(updated_at DESC) WHERE scope='global';

-- Personal bindings are not organization-wide employee edits. They do not
-- invalidate that employee's other users or change any job's ACL.
CREATE TABLE ai_personal_skills (
 id bigserial PRIMARY KEY, owner_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 actor_revision bigint NOT NULL, agent_id bigint NOT NULL REFERENCES ai_agents(id) ON DELETE CASCADE,
 agent_revision bigint NOT NULL, skill_id bigint NOT NULL REFERENCES ai_skills(id) ON DELETE CASCADE,
 skill_revision bigint NOT NULL, pattern text NOT NULL CHECK (length(pattern) BETWEEN 1 AND 400),
 name text NOT NULL DEFAULT '', prompt text NOT NULL DEFAULT '',
 first_run bigint NOT NULL, second_run bigint NOT NULL, study_run bigint NOT NULL DEFAULT 0,
 state text NOT NULL CHECK (state IN ('generating','active','disabled','failed','removed')),
 revision bigint NOT NULL DEFAULT 1, uses bigint NOT NULL DEFAULT 0,
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
 CHECK (first_run<>second_run)
);
CREATE INDEX ai_personal_skill_scope ON ai_personal_skills(owner_id,actor_revision,agent_id,skill_id,state);
CREATE UNIQUE INDEX ai_personal_skill_match ON ai_personal_skills(owner_id,actor_revision,agent_id,agent_revision,skill_id,skill_revision,pattern)
 WHERE state<>'removed';
