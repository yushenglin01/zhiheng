SET LOCAL lock_timeout='5s';
CREATE TABLE wiki_memberships(
 id bigserial PRIMARY KEY,
 book_id bigint NOT NULL REFERENCES wiki_books(id) ON DELETE CASCADE,
 owner_revision bigint NOT NULL,
 materials_hash char(64) NOT NULL,
 subject_id bigint NOT NULL DEFAULT 0,
 department text NOT NULL DEFAULT '',
 agent_id bigint NOT NULL DEFAULT 0,
 agent_revision bigint NOT NULL DEFAULT 0,
 rights jsonb NOT NULL,
 CHECK((subject_id>0)<>(department<>'')),
 UNIQUE(book_id,subject_id,department,agent_id)
);
CREATE INDEX wiki_member_lookup ON wiki_memberships(subject_id,department,agent_id);
CREATE TABLE wiki_articles(
 id bigserial PRIMARY KEY,
 book_id bigint NOT NULL REFERENCES wiki_books(id) ON DELETE CASCADE,
 materials_hash char(64) NOT NULL,
 category text NOT NULL,
 title text NOT NULL,
 body text NOT NULL,
 revision bigint NOT NULL,
 author_id bigint NOT NULL REFERENCES users(id),
 author_name text NOT NULL,
 updated_at timestamptz NOT NULL DEFAULT now(),
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX wiki_article_lookup ON wiki_articles(book_id,materials_hash,category);
