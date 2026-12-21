SET LOCAL lock_timeout = '5s';
CREATE TABLE ai_memory_settings (
 owner_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 agent_id bigint NOT NULL REFERENCES ai_agents(id) ON DELETE CASCADE,
 skill_id bigint NOT NULL REFERENCES ai_skills(id) ON DELETE CASCADE,
 enabled boolean NOT NULL DEFAULT false, consolidate boolean NOT NULL DEFAULT false,
 revision bigint NOT NULL DEFAULT 1, last_cycle timestamptz, updated_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(owner_id,agent_id,skill_id)
);
CREATE INDEX ai_memory_cycle ON ai_memory_settings(last_cycle) WHERE consolidate;
CREATE TABLE ai_memory_inbox (
 id bigserial PRIMARY KEY, owner_id bigint NOT NULL, agent_id bigint NOT NULL, skill_id bigint NOT NULL,
 kind varchar(16) NOT NULL CHECK(kind in ('preference','summary')),
 body varchar(240) NOT NULL, score int NOT NULL DEFAULT 1, sources text NOT NULL DEFAULT '',
 revision bigint NOT NULL DEFAULT 1,
 expires_at timestamptz NOT NULL DEFAULT now()+interval '7 days',
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
 FOREIGN KEY(owner_id,agent_id,skill_id) REFERENCES ai_memory_settings(owner_id,agent_id,skill_id) ON DELETE CASCADE,
 UNIQUE(owner_id,agent_id,skill_id,kind,body)
);
CREATE INDEX ai_memory_inbox_expiry ON ai_memory_inbox(expires_at);
CREATE TABLE ai_memory_links (
 id bigserial PRIMARY KEY, note_id bigint NOT NULL REFERENCES ai_memories(id) ON DELETE CASCADE,
 revision bigint NOT NULL, agent_id bigint NOT NULL REFERENCES ai_agents(id) ON DELETE CASCADE,
 skill_id bigint NOT NULL REFERENCES ai_skills(id) ON DELETE CASCADE, created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(note_id,agent_id,skill_id)
);
CREATE INDEX ai_memory_target ON ai_memory_links(agent_id,skill_id);
ALTER TABLE ai_memories ADD COLUMN recalls bigint NOT NULL DEFAULT 0, ADD COLUMN last_recall timestamptz;
-- Source edits immediately invalidate outbound references and drafts.
CREATE FUNCTION ai_note_invalidate() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 DELETE FROM ai_memory_links WHERE note_id=OLD.id;
 DELETE FROM ai_memory_inbox WHERE owner_id=OLD.owner_id AND agent_id=OLD.agent_id AND skill_id=OLD.skill_id
 AND (kind='summary' OR body=OLD.body);
 RETURN OLD;
END;
$$;
CREATE TRIGGER invalidate_memory_links AFTER DELETE OR UPDATE OF revision ON ai_memories
 FOR EACH ROW EXECUTE FUNCTION ai_note_invalidate();

