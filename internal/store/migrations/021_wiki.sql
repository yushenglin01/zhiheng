SET LOCAL lock_timeout = '5s';
CREATE TABLE wiki_books(
 id bigserial PRIMARY KEY, owner_id bigint NOT NULL REFERENCES users(id), title varchar(80) NOT NULL,
 focus varchar(80) NOT NULL, materials jsonb NOT NULL CHECK(jsonb_typeof(materials)='array'),
 revision bigint NOT NULL DEFAULT 1, auto_refresh boolean NOT NULL DEFAULT false,
 indexed_at timestamptz NOT NULL DEFAULT now(), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX wiki_owner ON wiki_books(owner_id,updated_at DESC);
CREATE INDEX wiki_refresh ON wiki_books(indexed_at) WHERE auto_refresh;
CREATE TABLE wiki_history(
 id bigserial PRIMARY KEY, book_id bigint NOT NULL REFERENCES wiki_books(id) ON DELETE CASCADE,
 revision bigint NOT NULL, action text NOT NULL, materials jsonb NOT NULL, page_key text NOT NULL DEFAULT '', note text NOT NULL DEFAULT '',
 created_at timestamptz NOT NULL DEFAULT now(), UNIQUE(book_id,revision)
);
CREATE INDEX wiki_note_versions ON wiki_history(book_id,page_key,revision DESC);
CREATE TABLE wiki_dispatches(
 id bigserial PRIMARY KEY, book_id bigint NOT NULL, book_revision bigint NOT NULL, owner_id bigint NOT NULL REFERENCES users(id),
 owner_revision bigint NOT NULL, base text NOT NULL, page_key text NOT NULL, target_stamp text NOT NULL,
 digest text NOT NULL, status varchar(16) NOT NULL CHECK(status IN ('pending','rejected','sending','uncertain','sent','cancelled','expired')),
 reviewer bigint REFERENCES users(id), mode text NOT NULL CHECK(mode IN ('draft','publish')), remote_id text NOT NULL DEFAULT '',
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX wiki_dispatch_once ON wiki_dispatches(owner_id,base,digest,mode) WHERE status IN ('pending','sending','sent','uncertain');
CREATE INDEX wiki_dispatch_queue ON wiki_dispatches(status,created_at);
CREATE INDEX wiki_dispatch_mine ON wiki_dispatches(owner_id,id DESC);

