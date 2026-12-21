SET LOCAL lock_timeout='5s';
-- No existing board changes mode or begins automatic continuation.
ALTER TABLE ai_boards ADD COLUMN policy jsonb;
CREATE TABLE ai_goal_attempts (
 id bigserial PRIMARY KEY, board_id bigint NOT NULL REFERENCES ai_boards(id),
 step integer NOT NULL, generation integer NOT NULL, run_id bigint NOT NULL UNIQUE REFERENCES ai_runs(id),
 check_revision bigint NOT NULL, slot varchar(64) NOT NULL DEFAULT '', state varchar(24) NOT NULL,
 detail text NOT NULL DEFAULT '', digest varchar(64) NOT NULL DEFAULT '', created_at timestamptz NOT NULL DEFAULT now(), ended_at timestamptz,
 UNIQUE(board_id,step,generation)
);
INSERT INTO access_menus(page,parent_id,name,sort) SELECT 'goals',parent_id,'持续目标',13 FROM access_menus WHERE page='agents';

