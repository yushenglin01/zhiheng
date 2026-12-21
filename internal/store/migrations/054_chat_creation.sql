SET LOCAL lock_timeout = '5s';
ALTER TABLE ai_runs ADD COLUMN artifact_kind text NOT NULL DEFAULT '',
 ADD COLUMN artifact_provider text NOT NULL DEFAULT '',
 ADD COLUMN artifact_voice text NOT NULL DEFAULT '',
 ADD COLUMN artifact_stamp text NOT NULL DEFAULT '',
 ADD COLUMN artifact_id bigint REFERENCES ai_media(id) ON DELETE SET NULL,
 ADD COLUMN artifact_error text NOT NULL DEFAULT '';
CREATE UNIQUE INDEX ai_run_artifact ON ai_runs(artifact_id) WHERE artifact_id IS NOT NULL;
