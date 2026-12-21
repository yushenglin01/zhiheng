SET LOCAL lock_timeout='5s';
CREATE TABLE knowledge_pages (
 document_id bigint NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
 revision bigint NOT NULL,
 page integer NOT NULL CHECK(page>0),
 body text NOT NULL,
 mime varchar(32) NOT NULL DEFAULT '',
 raster bytea,
 source varchar(64) NOT NULL DEFAULT '',
 PRIMARY KEY(document_id,page)
);
CREATE TABLE knowledge_chunks(
 id bigserial PRIMARY KEY,
 document_id bigint NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
 revision bigint NOT NULL,
 page integer NOT NULL,
 paragraph integer NOT NULL,
 body text NOT NULL,
 embedding jsonb NOT NULL,
 terms text NOT NULL,
 lexemes tsvector GENERATED ALWAYS AS (to_tsvector('simple'::regconfig,terms)) STORED
);
CREATE INDEX knowledge_chunks_document ON knowledge_chunks(document_id,revision);
CREATE INDEX knowledge_chunks_fts ON knowledge_chunks USING GIN(lexemes);
CREATE TABLE knowledge_lexicons (
 id bigserial PRIMARY KEY,
 groups jsonb NOT NULL,
 author_id bigint NOT NULL REFERENCES users(id),
 created_at timestamptz NOT NULL DEFAULT now()
);
