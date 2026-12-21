SET LOCAL lock_timeout = '5s';
ALTER TABLE content_writing ADD COLUMN operation varchar(24) NOT NULL DEFAULT '';
CREATE TABLE content_templates(
 id bigserial PRIMARY KEY, owner_id bigint NOT NULL REFERENCES users(id),
 dept varchar(48) NOT NULL, revision bigint NOT NULL DEFAULT 1 CHECK (revision>0),
 design jsonb NOT NULL CHECK (jsonb_typeof(design)='object'),
 updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX content_template_owner ON content_templates(owner_id,dept,updated_at DESC);
