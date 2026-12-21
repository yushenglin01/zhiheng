SET LOCAL lock_timeout='5s';
ALTER TABLE ai_runs ADD COLUMN quote_fragment text NOT NULL DEFAULT '',
 ADD COLUMN effort varchar(10) NOT NULL DEFAULT '';
CREATE TABLE ai_thread_queue (
 id bigserial PRIMARY KEY, thread_id bigint NOT NULL REFERENCES ai_threads(id),
 anchor_id bigint NOT NULL REFERENCES ai_runs(id), owner_id bigint NOT NULL REFERENCES users(id), owner_revision bigint NOT NULL,
 public_key varchar(64) NOT NULL, question text NOT NULL, request_id varchar(80) NOT NULL,
 state varchar(16) NOT NULL CHECK(state IN ('waiting','dispatched','blocked','cancelled')),
 run_id bigint UNIQUE REFERENCES ai_runs(id), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(owner_id,public_key)
);
CREATE INDEX ai_thread_waiting ON ai_thread_queue(thread_id,id) WHERE state='waiting';
CREATE INDEX ai_thread_queue_history ON ai_thread_queue(owner_id,thread_id,id DESC);
