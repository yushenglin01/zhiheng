-- Keep 1.2 records immutable. Only new interactive submissions receive a thread.
SET LOCAL lock_timeout = '5s';
CREATE TABLE ai_threads (
 id bigserial PRIMARY KEY, owner_id bigint NOT NULL REFERENCES users(id), owner_revision bigint NOT NULL,
 agent_id bigint NOT NULL REFERENCES ai_agents(id), skill_id bigint NOT NULL, source_id bigint,
 override_id bigint, title varchar(80) NOT NULL, pinned boolean NOT NULL DEFAULT false,
 state varchar(12) NOT NULL CHECK(state IN ('open','archive','trash')),
 revision bigint NOT NULL DEFAULT 1, created_at timestamptz NOT NULL DEFAULT now(),updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ai_threads_owner ON ai_threads(owner_id,owner_revision,agent_id,state,pinned DESC,updated_at DESC);
ALTER TABLE ai_runs ADD COLUMN thread_id bigint REFERENCES ai_threads(id), ADD COLUMN hidden boolean NOT NULL DEFAULT false,
 ADD COLUMN override_id bigint, ADD COLUMN quote_id bigint REFERENCES ai_runs(id), ADD COLUMN replaced_id bigint REFERENCES ai_runs(id),
 ADD COLUMN file_count integer NOT NULL DEFAULT 0, ADD COLUMN file_stamp varchar(64) NOT NULL DEFAULT '';
CREATE INDEX ai_run_thread ON ai_runs(thread_id,id DESC) WHERE NOT hidden AND thread_id IS NOT NULL;
CREATE TABLE ai_files (
 id bigserial PRIMARY KEY, owner_id bigint NOT NULL REFERENCES users(id), run_id bigint NOT NULL REFERENCES ai_runs(id) ON DELETE CASCADE,
 name varchar(150) NOT NULL, mime varchar(100) NOT NULL, digest varchar(64) NOT NULL,
 size_bytes bigint NOT NULL, content bytea NOT NULL, extracted text NOT NULL DEFAULT '', created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(run_id,name)
);
CREATE INDEX ai_files_owner ON ai_files(owner_id);
CREATE INDEX ai_files_run ON ai_files(run_id);

