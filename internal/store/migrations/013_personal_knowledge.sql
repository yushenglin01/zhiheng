SET LOCAL lock_timeout = '5s';
CREATE TABLE ai_memories (
 id bigserial PRIMARY KEY, owner_id bigint NOT NULL REFERENCES users(id),
 agent_id bigint NOT NULL REFERENCES ai_agents(id) ON DELETE CASCADE,
 skill_id bigint NOT NULL REFERENCES ai_skills(id) ON DELETE CASCADE,
 kind varchar(16) NOT NULL CHECK(kind IN ('question','preference')), body varchar(500) NOT NULL,
 revision bigint NOT NULL DEFAULT 1, pinned boolean NOT NULL DEFAULT false, expires_at timestamptz,
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ai_private_notes ON ai_memories(owner_id,agent_id,skill_id);
CREATE INDEX ai_note_expiry ON ai_memories(expires_at) WHERE expires_at IS NOT NULL;
ALTER TABLE ai_runs
 ADD COLUMN memory_refs text NOT NULL DEFAULT '',
 ADD COLUMN memory_count integer NOT NULL DEFAULT 0;
-- Personal dossiers only retain references, never copied document contents.
CREATE TABLE knowledge_briefs (
 id bigserial PRIMARY KEY, owner_id bigint NOT NULL REFERENCES users(id),
 title varchar(80) NOT NULL, focus varchar(100) NOT NULL DEFAULT '',
 materials jsonb NOT NULL CHECK(jsonb_typeof(materials)='array'),
 remote boolean NOT NULL DEFAULT false, revision bigint NOT NULL DEFAULT 1,
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX knowledge_brief_owner ON knowledge_briefs(owner_id,updated_at DESC);
