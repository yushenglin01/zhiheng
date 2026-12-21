-- Optional context cache stays private. Older runs remain valid as-is.
SET LOCAL lock_timeout='5s';
ALTER TABLE ai_runs ADD COLUMN history_cache text NOT NULL DEFAULT '',
 ADD COLUMN file_route text NOT NULL DEFAULT '';
