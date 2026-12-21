SET LOCAL lock_timeout='5s';
CREATE TABLE ai_media (
 id bigserial PRIMARY KEY, owner_id bigint NOT NULL REFERENCES users(id), owner_revision bigint NOT NULL,
 run_id bigint REFERENCES ai_runs(id) ON DELETE CASCADE,
 provider varchar(48) NOT NULL, service_stamp varchar(64) NOT NULL, kind varchar(20) NOT NULL,
 prompt text NOT NULL, voice varchar(64) NOT NULL DEFAULT '', source_name text NOT NULL DEFAULT '',
 public_key varchar(64) NOT NULL, fingerprint varchar(64) NOT NULL, request_id varchar(80) NOT NULL,
 state varchar(20) NOT NULL, detail text NOT NULL DEFAULT '', handle text NOT NULL DEFAULT '',
 next_at timestamptz, submitted_at timestamptz, ended_at timestamptz, expired_at timestamptz NOT NULL,
 mime varchar(80) NOT NULL DEFAULT '', filename text NOT NULL DEFAULT '', size_bytes bigint NOT NULL DEFAULT 0,
 revision bigint NOT NULL DEFAULT 1, created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(owner_id,public_key)
);
CREATE INDEX media_run ON ai_media(run_id) WHERE run_id IS NOT NULL;
CREATE INDEX media_owner ON ai_media(owner_id,owner_revision,id DESC);
CREATE INDEX media_queue ON ai_media(next_at,id) WHERE next_at IS NOT NULL;
CREATE INDEX media_retention ON ai_media(expired_at) WHERE state NOT IN ('removed','expired');
CREATE TABLE ai_media_content (
 media_id bigint PRIMARY KEY REFERENCES ai_media(id) ON DELETE CASCADE,
 body bytea NOT NULL CHECK(octet_length(body)>0 AND octet_length(body)<=33554432), digest varchar(64) NOT NULL
);
INSERT INTO access_menus(page,parent_id,name,sort) SELECT 'media',parent_id,'多媒体',17 FROM access_menus WHERE page='agents';

