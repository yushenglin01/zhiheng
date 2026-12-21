SET LOCAL lock_timeout = '5s';
CREATE TABLE cards (
    id bigserial PRIMARY KEY,
    owner_id bigint NOT NULL REFERENCES users(id),
    revision bigint NOT NULL,
    source_id bigint NOT NULL REFERENCES sources(id),
    release_id bigint NOT NULL REFERENCES releases(id),
    title varchar(64) NOT NULL,
    layout text NOT NULL CHECK(layout IN ('chart','totals','table')),
    days integer NOT NULL CHECK(days BETWEEN 0 AND 366),
    plan text NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL
);
CREATE INDEX cards_owner ON cards (owner_id,revision,updated_at DESC,id DESC);
