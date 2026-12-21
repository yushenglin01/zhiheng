SET LOCAL lock_timeout='5s';
CREATE TABLE knowledge_imports (
 owner_id bigint NOT NULL REFERENCES users(id),
 token varchar(64) NOT NULL,
 digest char(64) NOT NULL,
 document_id bigint NOT NULL UNIQUE REFERENCES documents(id) ON DELETE CASCADE,
 created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(owner_id,token)
);
ALTER TABLE documents ADD COLUMN page_count integer NOT NULL DEFAULT 0;
