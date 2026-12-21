SET LOCAL lock_timeout='5s';
CREATE TABLE ai_triggers (
 id bigserial PRIMARY KEY, owner_id bigint NOT NULL REFERENCES users(id), owner_revision bigint NOT NULL,
 revision bigint NOT NULL DEFAULT 1, name varchar(48) NOT NULL, pattern varchar(32) NOT NULL,
 spec jsonb NOT NULL, stamp text NOT NULL DEFAULT '', enabled boolean NOT NULL, archived boolean NOT NULL DEFAULT false,
 secret_hash varchar(64) NOT NULL DEFAULT '', next_at timestamptz, last_at timestamptz,
 issue text NOT NULL DEFAULT '', created_at timestamptz NOT NULL DEFAULT now(),updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX trigger_owners ON ai_triggers(owner_id,id DESC) WHERE NOT archived;
CREATE INDEX trigger_next ON ai_triggers(next_at) WHERE enabled AND NOT archived;
CREATE INDEX trigger_pattern ON ai_triggers(pattern,owner_id) WHERE enabled AND NOT archived;
CREATE TABLE ai_events (
 id bigserial PRIMARY KEY, trigger_id bigint NOT NULL REFERENCES ai_triggers(id), revision bigint NOT NULL,
 event_key varchar(64) NOT NULL, digest varchar(64) NOT NULL, origin varchar(32) NOT NULL,
 body jsonb NOT NULL, chain jsonb NOT NULL, state varchar(16) NOT NULL,
 target varchar(24) NOT NULL, result_id bigint NOT NULL DEFAULT 0, issue text NOT NULL DEFAULT '',
 created_at timestamptz NOT NULL DEFAULT now(), ended_at timestamptz,
 UNIQUE(trigger_id,event_key)
);
CREATE INDEX event_waiting ON ai_events(id) WHERE state='queued';
CREATE INDEX event_rate ON ai_events(trigger_id,ended_at DESC) WHERE state='sent';
CREATE INDEX event_history ON ai_events(trigger_id,id DESC);
CREATE INDEX event_flow ON ai_events(result_id) WHERE target='flow' AND state='sent';

INSERT INTO access_menus(page,parent_id,name,sort) SELECT 'triggers',parent_id,'触发器',16 FROM access_menus WHERE page='agents';
