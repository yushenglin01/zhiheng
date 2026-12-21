-- Alias-only tool bindings. External services are registered by operators.
SET LOCAL lock_timeout = '5s';
CREATE TABLE ai_tools (
 id bigserial PRIMARY KEY, code varchar(48) NOT NULL UNIQUE, name varchar(48) NOT NULL UNIQUE,
 note varchar(240) NOT NULL DEFAULT '', service varchar(48) NOT NULL, remote varchar(96) NOT NULL,
 active boolean NOT NULL DEFAULT true, builtin boolean NOT NULL DEFAULT false,
 revision bigint NOT NULL DEFAULT 1, UNIQUE(service,remote)
);
ALTER TABLE ai_skills ADD COLUMN tool_id bigint REFERENCES ai_tools(id) ON DELETE RESTRICT;
ALTER TABLE ai_skills ADD CONSTRAINT ai_skill_type CHECK ((kind='tool')=(tool_id IS NOT NULL));
CREATE INDEX ai_skill_tool ON ai_skills(tool_id) WHERE tool_id IS NOT NULL;
ALTER TABLE ai_runs ADD COLUMN tool_revision bigint NOT NULL DEFAULT 0;
ALTER TABLE ai_runs ADD COLUMN provider_version varchar(80) NOT NULL DEFAULT '';
ALTER TABLE ai_runs ADD COLUMN execution_input text NOT NULL DEFAULT '';
ALTER TABLE ai_runs ADD COLUMN tool_name varchar(140) NOT NULL DEFAULT '';
INSERT INTO access_menus(page,parent_id,name,sort)
 SELECT 'tools',parent_id,'工具管理',60 FROM access_menus WHERE page='skills';
