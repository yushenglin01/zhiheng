SET LOCAL lock_timeout='5s';
ALTER TABLE documents ADD COLUMN managed boolean NOT NULL DEFAULT false,
 ADD COLUMN retired boolean NOT NULL DEFAULT false;
CREATE TABLE knowledge_mounts (
 alias varchar(48) PRIMARY KEY,
 stamp char(64) NOT NULL,
 owner_id bigint NOT NULL REFERENCES users(id),
 owner_revision bigint NOT NULL,
 revision bigint NOT NULL,
 enabled boolean NOT NULL DEFAULT false,
 minutes integer NOT NULL CHECK(minutes BETWEEN 5 AND 1440),
 next_at timestamptz NOT NULL DEFAULT now(),
 checked_at timestamptz,
 issue text NOT NULL DEFAULT ''
);
CREATE TABLE knowledge_mount_files (
 id bigserial PRIMARY KEY,
 alias varchar(48) NOT NULL REFERENCES knowledge_mounts(alias),
 path text NOT NULL,
 digest text NOT NULL DEFAULT '',
 document_id bigint UNIQUE REFERENCES documents(id) ON DELETE SET NULL,
 state text NOT NULL,
 attempts int NOT NULL DEFAULT 0,
 issue text NOT NULL DEFAULT '',
 updated_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(alias,path)
);
