SET LOCAL lock_timeout='5s';
CREATE TABLE embed_grants(
 id bigserial PRIMARY KEY, alias varchar(48) NOT NULL, owner_id bigint NOT NULL REFERENCES users(id),
 owner_revision bigint NOT NULL, session_digest char(64) NOT NULL,
 digest char(64) NOT NULL UNIQUE, stamp char(64) NOT NULL,
 agent_id bigint NOT NULL REFERENCES ai_agents(id), skill_id bigint NOT NULL REFERENCES ai_skills(id),
 source_id bigint REFERENCES sources(id),
 created_at timestamptz NOT NULL DEFAULT now(),expires_at timestamptz NOT NULL,revoked_at timestamptz
);
CREATE INDEX embed_owner ON embed_grants(owner_id,id DESC);
ALTER TABLE ai_runs ADD COLUMN embed_id bigint REFERENCES embed_grants(id);
CREATE INDEX embed_runs ON ai_runs(embed_id,id DESC) WHERE embed_id IS NOT NULL;
INSERT INTO access_menus(page,parent_id,name,sort)
 SELECT 'embeds',parent_id,'嵌入授权',76 FROM access_menus WHERE page='agents';

