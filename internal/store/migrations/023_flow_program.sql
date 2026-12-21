SET LOCAL lock_timeout = '5s';
ALTER TABLE ai_flow_runs ADD COLUMN arguments text NOT NULL DEFAULT '{}' CHECK(octet_length(arguments)<=16384);
CREATE TABLE ai_flow_journal (
 id bigserial PRIMARY KEY, owner_id bigint NOT NULL REFERENCES users(id), agent_id bigint NOT NULL REFERENCES ai_agents(id) ON DELETE CASCADE,
 flow_id bigint NOT NULL REFERENCES ai_flows(id),run_id bigint NOT NULL REFERENCES ai_flow_runs(id), step text NOT NULL,
 section text NOT NULL, label text NOT NULL, retired boolean NOT NULL DEFAULT false,
 created_at timestamptz NOT NULL DEFAULT now(), UNIQUE(run_id,step)
);
CREATE INDEX ai_flow_journal_visible ON ai_flow_journal(owner_id,agent_id,id DESC) WHERE NOT retired;

