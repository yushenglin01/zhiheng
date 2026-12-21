SET LOCAL lock_timeout='5s';
CREATE TABLE ai_delegation_receipts (
 run_id bigint PRIMARY KEY REFERENCES ai_runs(id) ON DELETE CASCADE,
 nonce_hash char(64) NOT NULL UNIQUE,
 service varchar(48) NOT NULL,
 accepted_at timestamptz NOT NULL DEFAULT now()
);
