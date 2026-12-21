-- Existing assignments remain explicit. Defaults only apply after opt-in.
SET LOCAL lock_timeout = '5s';
ALTER TABLE ai_agents ADD COLUMN bindings jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(bindings)='object');
ALTER TABLE ai_templates ADD COLUMN shared boolean NOT NULL DEFAULT false, ADD COLUMN description varchar(240) NOT NULL DEFAULT '';
CREATE INDEX ai_shared_templates ON ai_templates(id DESC) WHERE shared;
CREATE TABLE ai_defaults (
 id integer PRIMARY KEY CHECK (id=1), revision bigint NOT NULL DEFAULT 1,
 model_id bigint NOT NULL REFERENCES ai_models(id),
 skills jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(skills)='array'),
 knowledge varchar(12) NOT NULL DEFAULT 'all' CHECK (knowledge IN ('all','local','remote','off'))
);
INSERT INTO ai_defaults(id,model_id) SELECT 1,id FROM ai_models WHERE code='local';
