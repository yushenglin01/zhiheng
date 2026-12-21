SET LOCAL lock_timeout='5s';
ALTER TABLE ai_boards ADD COLUMN parent_run_id bigint REFERENCES ai_runs(id),
 ADD COLUMN parent_agent_id bigint,
 ADD CONSTRAINT ai_board_chat CHECK ((parent_run_id IS NULL) = (parent_agent_id IS NULL));
CREATE INDEX ai_board_chat_runs ON ai_boards(owner_id,owner_revision,parent_run_id) WHERE parent_run_id IS NOT NULL;
CREATE INDEX ai_board_updated ON ai_boards(updated_at DESC,id DESC);
CREATE TABLE ai_goal_artifacts (
 id bigserial PRIMARY KEY, board_id bigint NOT NULL REFERENCES ai_boards(id),
 step integer NOT NULL CHECK(step BETWEEN 1 AND 48), run_id bigint NOT NULL REFERENCES ai_runs(id),
 slot varchar(64) NOT NULL, version integer NOT NULL CHECK(version>0),
 body text NOT NULL CHECK(octet_length(body)<=32000 AND json_typeof(body::json)='object'),
 digest varchar(64) NOT NULL, author_id bigint NOT NULL REFERENCES users(id),
 origin varchar(10) NOT NULL CHECK(origin IN ('employee','owner')),
 created_at timestamptz NOT NULL DEFAULT now(), UNIQUE(board_id,slot,version)
);
ALTER TABLE ai_goal_attempts ADD COLUMN artifact_id bigint REFERENCES ai_goal_artifacts(id);
