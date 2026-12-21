-- All previous employee and workflow runs remain independent.
SET LOCAL lock_timeout = '5s';
CREATE TABLE ai_teams (
 id bigserial PRIMARY KEY, name varchar(48) NOT NULL, note varchar(240) NOT NULL DEFAULT '',
 lead_id bigint NOT NULL, coordinator boolean NOT NULL DEFAULT false,
 members jsonb NOT NULL CHECK(jsonb_typeof(members)='array'),
 enabled boolean NOT NULL DEFAULT true, archived boolean NOT NULL DEFAULT false,
 revision bigint NOT NULL DEFAULT 1, created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX team_names ON ai_teams(lower(name)) WHERE NOT archived;
-- Pausing leaves the assignment in place. Archiving releases it.
CREATE TABLE ai_team_seats (
 agent_id bigint PRIMARY KEY REFERENCES ai_agents(id) ON DELETE RESTRICT,
 team_id bigint NOT NULL REFERENCES ai_teams(id) ON DELETE RESTRICT
);
CREATE INDEX team_seats_team ON ai_team_seats(team_id);
CREATE TABLE ai_boards (
 id bigserial PRIMARY KEY, owner_id bigint NOT NULL REFERENCES users(id), owner_revision bigint NOT NULL,
 kind varchar(16) NOT NULL, team_id bigint REFERENCES ai_teams(id), team_revision bigint NOT NULL DEFAULT 0,
 public_key varchar(64) NOT NULL, fingerprint varchar(64) NOT NULL, title varchar(80) NOT NULL,
 goal text NOT NULL, criteria text NOT NULL DEFAULT '', limits text NOT NULL DEFAULT '',
 share boolean NOT NULL DEFAULT false, inspect boolean NOT NULL DEFAULT false,
 state varchar(24) NOT NULL, issue text NOT NULL DEFAULT '', steps jsonb NOT NULL CHECK(jsonb_typeof(steps)='array'),
 journal jsonb NOT NULL CHECK(jsonb_typeof(journal)='array'),
 revision bigint NOT NULL DEFAULT 1, request_id varchar(80) NOT NULL,
 next_at timestamptz, expires_at timestamptz NOT NULL, created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(owner_id,kind,public_key)
);
CREATE INDEX boards_active ON ai_boards(next_at,id) WHERE next_at IS NOT NULL;
CREATE INDEX boards_teams ON ai_boards(team_id,state);
CREATE INDEX boards_owner ON ai_boards(owner_id,owner_revision,kind,id DESC);
ALTER TABLE ai_runs ADD COLUMN board_id bigint REFERENCES ai_boards(id), ADD COLUMN delegation varchar(64) NOT NULL DEFAULT '', ADD COLUMN context_ids jsonb NOT NULL DEFAULT '[]';
CREATE INDEX board_jobs ON ai_runs(board_id,id) WHERE board_id IS NOT NULL;
INSERT INTO access_menus(page,parent_id,name,sort)
 SELECT 'teams',parent_id,'协作团队',12 FROM access_menus WHERE page='agents';

