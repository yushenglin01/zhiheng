SET LOCAL lock_timeout='5s';
CREATE TABLE telemetry_policy(
 id smallint PRIMARY KEY CHECK(id=1), enabled boolean NOT NULL DEFAULT false,
 sample_percent smallint NOT NULL DEFAULT 100 CHECK(sample_percent BETWEEN 1 AND 100),
 target varchar(64) NOT NULL DEFAULT '', checked_at timestamptz,
 since timestamptz, revision bigint NOT NULL DEFAULT 1
);
INSERT INTO telemetry_policy (id) VALUES (1);
CREATE TABLE telemetry_receipts(
 run_id bigint PRIMARY KEY REFERENCES ai_runs(id) ON DELETE CASCADE,
 delivered boolean NOT NULL,attempts smallint NOT NULL CHECK(attempts BETWEEN 1 AND 3),
 updated_at timestamptz NOT NULL DEFAULT now(),next_at timestamptz NOT NULL
);
CREATE INDEX telemetry_by_run_end ON ai_runs(ended_at,id) WHERE ended_at IS NOT NULL;
CREATE INDEX telemetry_retention ON telemetry_receipts(updated_at);
