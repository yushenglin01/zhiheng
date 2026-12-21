SET LOCAL lock_timeout='5s';
ALTER TABLE ai_runs ADD COLUMN stop_requested_at timestamptz,
 ADD COLUMN transcript_until timestamptz;
CREATE INDEX ai_transcript_consents ON ai_runs(transcript_until,id) WHERE transcript_until IS NOT NULL;
CREATE INDEX ai_recovery_running ON ai_runs(started_at,id) WHERE state='running';
CREATE TABLE ai_decision_policies(
 scenario text PRIMARY KEY CHECK(scenario IN ('routing','worker','goal')),
 mode text NOT NULL DEFAULT 'off' CHECK(mode IN ('off','shadow','active')),
 threshold integer NOT NULL DEFAULT 85 CHECK(threshold BETWEEN 50 AND 100),
 revision bigint NOT NULL DEFAULT 1, updated_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO ai_decision_policies(scenario) VALUES ('routing'),('worker'),('goal');
CREATE TABLE ai_decision_events(
 id bigserial PRIMARY KEY, scenario text NOT NULL REFERENCES ai_decision_policies(scenario),
 revision bigint NOT NULL, mode text NOT NULL, threshold integer NOT NULL, signal text NOT NULL,
 previous text NOT NULL, proposed text NOT NULL DEFAULT '', effective text NOT NULL, confidence integer NOT NULL DEFAULT 0,
 reason text NOT NULL DEFAULT 'queued',created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ai_decision_queue ON ai_decision_events(id) WHERE reason='queued';
CREATE INDEX ai_decision_retention ON ai_decision_events(created_at);
CREATE TABLE ai_recoveries(
 id bigserial PRIMARY KEY, actor_id bigint NOT NULL REFERENCES users(id),
 run_id bigint NOT NULL UNIQUE REFERENCES ai_runs(id), agent_id bigint NOT NULL, reason text NOT NULL, created_at timestamptz NOT NULL DEFAULT now()
);
