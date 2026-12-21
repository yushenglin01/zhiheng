SET LOCAL lock_timeout = '5s';
-- Keep the per-attempt ceiling when the upstream omits usage or a worker exits.
-- Historical calls without a counter use the largest pre-existing response cap.
ALTER TABLE ai_usage ADD COLUMN output_reserved integer NOT NULL DEFAULT 1600
 CHECK (output_reserved BETWEEN 1 AND 100000000);

