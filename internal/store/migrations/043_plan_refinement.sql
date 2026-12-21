SET LOCAL lock_timeout='5s';
-- Persist only the approved grouping and row index. Filter values stay with
-- the protected result and are re-resolved at execution.
ALTER TABLE ai_runs ADD COLUMN drill_row integer NOT NULL DEFAULT 0,
 ADD COLUMN drill_group varchar(128) NOT NULL DEFAULT '';
