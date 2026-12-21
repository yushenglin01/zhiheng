SET LOCAL lock_timeout = '5s';
ALTER TABLE ai_skills ADD COLUMN archived boolean NOT NULL DEFAULT false,
 ADD COLUMN merged_into bigint NOT NULL DEFAULT 0, ADD CONSTRAINT archived_inactive CHECK(NOT archived OR NOT active);
CREATE TABLE ai_skill_assets(
 ref char(40) PRIMARY KEY, digest char(64) NOT NULL, content bytea NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(), CHECK(octet_length(content) BETWEEN 1 AND 3145728)
);
CREATE INDEX ai_skill_asset_digest ON ai_skill_assets(digest);
CREATE TABLE ai_skill_locks(
 skill_id bigint PRIMARY KEY REFERENCES ai_skills(id) ON DELETE CASCADE,
 owner_id bigint NOT NULL REFERENCES users(id), reason text NOT NULL, created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE ai_skill_suggestions(
 id bigserial PRIMARY KEY, skill_id bigint NOT NULL DEFAULT 0, base bigint NOT NULL,
 author_id bigint NOT NULL REFERENCES users(id), reviewer_id bigint REFERENCES users(id),
 subject text NOT NULL, body text NOT NULL, kind text NOT NULL, state text NOT NULL DEFAULT 'pending',
 response text NOT NULL DEFAULT '', created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ai_skill_pending ON ai_skill_suggestions(state,id DESC);
CREATE TABLE ai_skill_batches(
 id bigserial PRIMARY KEY, operator_id bigint NOT NULL REFERENCES users(id), action text NOT NULL,
 selection jsonb NOT NULL, before_data jsonb NOT NULL, after_digest char(64) NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now()
);
