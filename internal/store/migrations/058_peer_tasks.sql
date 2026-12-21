SET LOCAL lock_timeout='5s';
ALTER TABLE ai_runs ADD COLUMN peer_task varchar(64) NOT NULL DEFAULT '',
 ADD COLUMN peer_context varchar(128) NOT NULL DEFAULT '',
 ADD COLUMN peer_message varchar(128) NOT NULL DEFAULT '';
CREATE UNIQUE INDEX ai_peer_task ON ai_runs(peer_task) WHERE peer_task<>'';
