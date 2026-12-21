-- Only new state. Existing operator-managed aliases remain in services.json.
SET LOCAL lock_timeout = '5s';
CREATE TABLE pg_connections (
    id bigserial PRIMARY KEY,
    alias text UNIQUE NOT NULL CHECK (alias ~ '^@[a-f0-9]{16}$'),
    name varchar(60) UNIQUE NOT NULL,
    target varchar(41) NOT NULL,
    endpoint text NOT NULL,
    login varchar(63) NOT NULL,
    secret bytea NOT NULL CHECK (octet_length(secret) > 28),
    active boolean NOT NULL,
    revision bigint NOT NULL CHECK (revision > 0),
    created_by bigint REFERENCES users(id) NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL
);
