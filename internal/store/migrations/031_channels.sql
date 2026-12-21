SET LOCAL lock_timeout='5s';
CREATE TABLE im_links (
 id bigserial PRIMARY KEY,alias varchar(48) NOT NULL,owner_id bigint NOT NULL REFERENCES users(id),
 owner_revision bigint NOT NULL,stamp char(64) NOT NULL,
 code_digest varchar(64) NOT NULL DEFAULT '',expires_at timestamptz,
 remote_user varchar(120) NOT NULL DEFAULT '',bound_at timestamptz,
 enabled boolean NOT NULL, agent_id bigint NOT NULL REFERENCES ai_agents(id),skill_id bigint NOT NULL REFERENCES ai_skills(id),source_id bigint REFERENCES sources(id),
 answer boolean NOT NULL DEFAULT false,signals boolean NOT NULL DEFAULT false,
 created_at timestamptz NOT NULL DEFAULT now(),updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX im_active_owner ON im_links(alias,owner_id) WHERE enabled;
CREATE UNIQUE INDEX im_active_remote ON im_links(alias,remote_user) WHERE enabled AND remote_user<>'';
CREATE UNIQUE INDEX im_code ON im_links(code_digest) WHERE code_digest<>'';
CREATE TABLE im_messages(
 id bigserial PRIMARY KEY, alias varchar(48) NOT NULL, link_id bigint NOT NULL REFERENCES im_links(id),
 event_key char(64) NOT NULL,digest char(64) NOT NULL,run_id bigint UNIQUE REFERENCES ai_runs(id),
 state varchar(16) NOT NULL CHECK(state IN ('waiting','queued','sending','delivered','failed','blocked')),
 attempts integer NOT NULL DEFAULT 0,http_code int NOT NULL DEFAULT 0,
 next_at timestamptz NOT NULL DEFAULT now(),created_at timestamptz NOT NULL DEFAULT now(),updated_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(alias,event_key)
);
CREATE INDEX im_jobs ON im_messages(next_at,id) WHERE state IN ('waiting','queued','sending');
CREATE INDEX im_history ON im_messages(link_id,id DESC);
INSERT INTO access_menus(page,parent_id,name,sort)
 SELECT 'channels',parent_id,'消息渠道',75 FROM access_menus WHERE page='agents';
