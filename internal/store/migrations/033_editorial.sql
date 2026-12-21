SET LOCAL lock_timeout='5s';
CREATE TABLE content_posts(
 id bigserial PRIMARY KEY, owner_id bigint NOT NULL REFERENCES users(id), owner_revision bigint NOT NULL,dept varchar(48) NOT NULL,
 reviewer_id bigint REFERENCES users(id),reviewer_revision bigint NOT NULL DEFAULT 0,
 state varchar(16) NOT NULL CHECK(state IN ('draft','pending','scheduled','published','rejected','withdrawn','blocked','archived')),
 revision bigint NOT NULL DEFAULT 1, title varchar(80) NOT NULL,title_key text NOT NULL,
 audience varchar(16) NOT NULL CHECK(audience IN ('department','workspace')),spec jsonb NOT NULL,
 scheduled_at timestamptz,published_at timestamptz, detail text NOT NULL DEFAULT '',
 created_at timestamptz NOT NULL DEFAULT now(),updated_at timestamptz NOT NULL DEFAULT now(),
 CHECK(reviewer_id IS NULL OR owner_id<>reviewer_id),
 CHECK(state<>'scheduled' OR (scheduled_at IS NOT NULL AND reviewer_id IS NOT NULL)),
 CHECK(state<>'published' OR (published_at IS NOT NULL AND reviewer_id IS NOT NULL))
);
CREATE INDEX content_author ON content_posts(owner_id,updated_at DESC);
CREATE INDEX content_inbox ON content_posts(dept,state,updated_at DESC);
CREATE INDEX content_releases ON content_posts(scheduled_at,id) WHERE state='scheduled';
CREATE INDEX content_title ON content_posts(title_key,state);
CREATE TABLE content_versions(
 id bigserial PRIMARY KEY,post_id bigint NOT NULL REFERENCES content_posts(id),
 revision bigint NOT NULL,actor_id bigint NOT NULL REFERENCES users(id),action varchar(24) NOT NULL,
 state varchar(16) NOT NULL, detail text NOT NULL DEFAULT '',spec jsonb NOT NULL,
 scheduled_at timestamptz, created_at timestamptz NOT NULL DEFAULT now(),UNIQUE(post_id,revision)
);
CREATE TABLE content_preferences(
 owner_id bigint PRIMARY KEY, revision bigint NOT NULL,style jsonb NOT NULL, updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE content_images(
 id bigserial PRIMARY KEY,owner_id bigint NOT NULL REFERENCES users(id),digest varchar(64) NOT NULL,
 width int NOT NULL,height int NOT NULL,body bytea NOT NULL CHECK(octet_length(body) BETWEEN 1 AND 2097152),
 created_at timestamptz NOT NULL DEFAULT now(), UNIQUE(owner_id,digest)
);
CREATE TABLE content_illustrations(
 version_id bigint NOT NULL REFERENCES content_versions(id),image_id bigint NOT NULL REFERENCES content_images(id),
 PRIMARY KEY(version_id,image_id)
);
CREATE INDEX content_image_usage ON content_illustrations(image_id);
CREATE TABLE content_writing(
 run_id bigint PRIMARY KEY REFERENCES ai_runs(id) ON DELETE CASCADE,
 sources jsonb NOT NULL,fingerprint varchar(64) NOT NULL
);
INSERT INTO access_menus(page,parent_id,name,sort) SELECT 'content',parent_id,'内容工作室',18 FROM access_menus WHERE page='agents';

