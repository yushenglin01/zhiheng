SET LOCAL lock_timeout = '5s';
ALTER TABLE wiki_articles
 ADD COLUMN managed_key text NOT NULL DEFAULT '',
 ADD COLUMN private_page boolean NOT NULL DEFAULT false,
 ADD COLUMN edited boolean NOT NULL DEFAULT true,
 ADD COLUMN archived boolean NOT NULL DEFAULT false,
 ADD COLUMN needs_review boolean NOT NULL DEFAULT false,
 ADD COLUMN evidence jsonb;
CREATE UNIQUE INDEX wiki_generated_page ON wiki_articles(book_id,materials_hash,managed_key) WHERE managed_key<>'';
CREATE TABLE wiki_recipes(
 book_id bigint PRIMARY KEY REFERENCES wiki_books(id) ON DELETE CASCADE,
 owner_revision bigint NOT NULL, revision bigint NOT NULL,
 stamp text NOT NULL, recipe jsonb NOT NULL,
 last_key text NOT NULL DEFAULT '', next_at timestamptz, updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE wiki_caches(
 book_id bigint PRIMARY KEY REFERENCES wiki_books(id) ON DELETE CASCADE,
 signature text NOT NULL, snapshot jsonb NOT NULL, updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE wiki_keys(
 id bigserial PRIMARY KEY, book_id bigint NOT NULL REFERENCES wiki_books(id) ON DELETE CASCADE,
 digest char(64) NOT NULL UNIQUE, prefix text NOT NULL, name text NOT NULL, scopes jsonb NOT NULL,
 owner_revision bigint NOT NULL, source_set text NOT NULL, issuer text NOT NULL DEFAULT '',
 expires_at timestamptz NOT NULL, revoked_at timestamptz, created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX wiki_key_book ON wiki_keys(book_id,id DESC);
CREATE TABLE wiki_jobs(
 id bigserial PRIMARY KEY, book_id bigint NOT NULL REFERENCES wiki_books(id) ON DELETE CASCADE,
 key_id bigint NOT NULL DEFAULT 0, owner_revision bigint NOT NULL, recipe_revision bigint NOT NULL,
 signature text NOT NULL, kind text NOT NULL, origin text NOT NULL, question text NOT NULL,
 state text NOT NULL CHECK(state IN ('queued','running','failed','succeeded','cancelled')),
 phase text NOT NULL, progress int NOT NULL, result jsonb, events jsonb,
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX wiki_one_live_job ON wiki_jobs(book_id) WHERE state IN ('queued','running');
CREATE INDEX wiki_job_history ON wiki_jobs(book_id,id DESC);
CREATE INDEX wiki_job_pending ON wiki_jobs(id) WHERE state='queued';
