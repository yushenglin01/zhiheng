SET LOCAL lock_timeout='5s';
CREATE TABLE ai_service_registry (
 id smallint PRIMARY KEY CHECK(id=1), revision bigint NOT NULL DEFAULT 1,
 settings jsonb NOT NULL DEFAULT '{}' CHECK(jsonb_typeof(settings)='object'),
 updated_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO ai_service_registry(id) VALUES (1);
CREATE TABLE ai_skill_credentials(
 skill_id bigint PRIMARY KEY REFERENCES ai_skills(id) ON DELETE CASCADE,
 service text NOT NULL, remote text NOT NULL, slot text NOT NULL, revision bigint NOT NULL,
 updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE ai_service_changes(
 id bigserial PRIMARY KEY, kind text NOT NULL, alias text NOT NULL, version text NOT NULL DEFAULT '',
 active boolean NOT NULL, revision bigint NOT NULL, actor_id bigint NOT NULL REFERENCES users(id),
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ai_service_history ON ai_service_changes(kind, alias, id DESC);
