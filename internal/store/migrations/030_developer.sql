SET LOCAL lock_timeout='5s';
CREATE TABLE dev_tokens (
 id bigserial PRIMARY KEY,user_id bigint NOT NULL REFERENCES users(id),user_revision bigint NOT NULL,
 name varchar(48) NOT NULL,prefix varchar(14) NOT NULL,digest char(64) UNIQUE NOT NULL,issuer text NOT NULL DEFAULT '',
 scopes jsonb NOT NULL CHECK(jsonb_typeof(scopes)='array'),source_ids jsonb NOT NULL CHECK(jsonb_typeof(source_ids)='array'),
 agent_ids jsonb NOT NULL CHECK(jsonb_typeof(agent_ids)='array'),
 created_at timestamptz NOT NULL DEFAULT now(),expires_at timestamptz NOT NULL,revoked_at timestamptz,last_used_at timestamptz
);
CREATE INDEX dev_owner_tokens ON dev_tokens(user_id,id DESC);
ALTER TABLE ai_runs ADD COLUMN token_id bigint REFERENCES dev_tokens(id);
CREATE INDEX dev_issued_jobs ON ai_runs(token_id) WHERE token_id IS NOT NULL;
CREATE TABLE dev_subscriptions (
 id bigserial PRIMARY KEY, owner_id bigint NOT NULL REFERENCES users(id),owner_revision bigint NOT NULL,
 alias varchar(48) NOT NULL, stamp char(64) NOT NULL,topics jsonb NOT NULL CHECK(jsonb_typeof(topics)='array'),
 enabled boolean NOT NULL DEFAULT true, created_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX dev_unique_dest ON dev_subscriptions(owner_id,alias) WHERE enabled;
CREATE TABLE dev_outbox (
 id bigserial PRIMARY KEY, subscription_id bigint NOT NULL REFERENCES dev_subscriptions(id),
 topic varchar(48) NOT NULL,ref_id bigint NOT NULL,phase varchar(32) NOT NULL,event_key char(64) NOT NULL,
 state varchar(16) NOT NULL DEFAULT 'queued' CHECK(state IN ('queued','sending','delivered','failed','cancelled')),
 attempts int NOT NULL DEFAULT 0, http_code int NOT NULL DEFAULT 0, next_at timestamptz NOT NULL DEFAULT now(),
 created_at timestamptz NOT NULL DEFAULT now(),updated_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(subscription_id,event_key)
);
CREATE INDEX dev_delivery_due ON dev_outbox(next_at,id) WHERE state IN ('queued','sending');
CREATE INDEX dev_delivery_history ON dev_outbox(subscription_id,id DESC);
INSERT INTO access_menus(page,parent_id,name,sort)
 SELECT 'developer',parent_id,'开发者中心',90 FROM access_menus WHERE page='agents';
