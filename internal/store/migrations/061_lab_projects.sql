SET LOCAL lock_timeout = '5s';

CREATE TABLE ai_lab_projects (
 id bigserial PRIMARY KEY,
 owner_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 code text NOT NULL CHECK (code ~ '^[a-z][a-z0-9_-]{1,31}$'),
 name text NOT NULL CHECK (length(name) BETWEEN 1 AND 48),
 revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0),
 files jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(files) = 'object'),
 packages jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(packages) = 'object'),
 archived boolean NOT NULL DEFAULT false,
 last_run bigint NOT NULL DEFAULT 0,
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE (owner_id,code)
);
CREATE INDEX ai_lab_project_list ON ai_lab_projects(owner_id, updated_at DESC) WHERE NOT archived;
