CREATE TABLE users (
 id BIGSERIAL PRIMARY KEY, login varchar(48) NOT NULL UNIQUE, name varchar(128) NOT NULL, role text NOT NULL CHECK(role IN('member','manager','admin')),
 dept varchar(128) NOT NULL, active boolean NOT NULL, revision bigint NOT NULL DEFAULT 1, must_change boolean NOT NULL DEFAULT false,
 password text NOT NULL, failures int NOT NULL DEFAULT 0, locked_until timestamptz,
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE sessions(
 id text PRIMARY KEY, user_id bigint REFERENCES users(id) ON DELETE CASCADE NOT NULL, revision bigint NOT NULL,
 expires_at timestamptz NOT NULL, created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX sessions_user ON sessions(user_id);
CREATE INDEX sessions_expire ON sessions(expires_at);
CREATE TABLE settings(key text PRIMARY KEY, value text NOT NULL);
CREATE TABLE sources(
 id bigserial PRIMARY KEY, name varchar(200) UNIQUE NOT NULL, kind text CHECK(kind IN('csv','postgres')) NOT NULL,
 connection text NOT NULL, columns text NOT NULL, draft text NOT NULL DEFAULT '{}', revision bigint NOT NULL DEFAULT 1,
 current_id bigint NOT NULL DEFAULT 0, snapshot_id bigint NOT NULL DEFAULT 0, refresh_minutes int NOT NULL DEFAULT 0,
 refresh_due timestamptz, created_by bigint REFERENCES users(id), created_at timestamptz NOT NULL, updated_at timestamptz NOT NULL
);
CREATE TABLE snapshots(
 id bigserial PRIMARY KEY, source_id bigint REFERENCES sources(id) NOT NULL, payload bytea NOT NULL, row_count int NOT NULL, checksum text NOT NULL, created_at timestamptz NOT NULL
);
CREATE INDEX snapshots_by_source ON snapshots(source_id,id DESC);
CREATE TABLE releases(
 id bigserial PRIMARY KEY, source_id bigint REFERENCES sources(id) NOT NULL, snapshot_id bigint REFERENCES snapshots(id) NOT NULL,
 spec text NOT NULL, previous_id bigint NOT NULL DEFAULT 0, phase text NOT NULL CHECK(phase IN('pending','building','ready','failed')),
 kind text NOT NULL, detail text NOT NULL DEFAULT '', start_day text NOT NULL DEFAULT '', end_day text NOT NULL DEFAULT '',
 actor_id bigint NOT NULL REFERENCES users(id), actor_revision bigint NOT NULL, created_at timestamptz NOT NULL, updated_at timestamptz NOT NULL
);
CREATE UNIQUE INDEX release_single ON releases(source_id) WHERE phase IN('pending','building');
CREATE INDEX releases_source ON releases(source_id, id DESC);
CREATE TABLE events(
 id bigserial PRIMARY KEY, actor_id bigint NOT NULL, actor_name text NOT NULL, action text NOT NULL, target text NOT NULL,
 outcome text NOT NULL, request_id text NOT NULL, created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX event_actor ON events(actor_id,id DESC);
CREATE INDEX event_by_action ON events(action,id DESC);
CREATE TABLE conversations(
 id bigserial PRIMARY KEY, owner_id bigint NOT NULL REFERENCES users(id), revision bigint NOT NULL, title text NOT NULL, source_id bigint NOT NULL REFERENCES sources(id),
 updated_at timestamptz NOT NULL, created_at timestamptz NOT NULL
);
CREATE INDEX conversation_owner ON conversations(owner_id,updated_at DESC);
CREATE TABLE messages(
 id bigserial PRIMARY KEY, conversation_id bigint NOT NULL REFERENCES conversations(id) ON DELETE CASCADE, question text NOT NULL,
 answer text NOT NULL, plan text NOT NULL, release_id bigint NOT NULL, created_at timestamptz NOT NULL
);
CREATE INDEX messages_by_conversation ON messages(conversation_id,id);
CREATE TABLE documents(
 id bigserial PRIMARY KEY, title text NOT NULL, body text NOT NULL, dept text NOT NULL, level text NOT NULL, revision bigint NOT NULL DEFAULT 1,
 owner_id bigint NOT NULL REFERENCES users(id), created_at timestamptz NOT NULL, updated_at timestamptz NOT NULL
);
CREATE TABLE reports(
 id bigserial PRIMARY KEY, name text NOT NULL, source_id bigint REFERENCES sources(id) NOT NULL, plan text NOT NULL, days int NOT NULL CHECK(days BETWEEN 1 AND 366),
 recipients text NOT NULL, owner_id bigint NOT NULL REFERENCES users(id), revision bigint NOT NULL DEFAULT 1, scheduled boolean NOT NULL DEFAULT false,
 run_time text NOT NULL DEFAULT '', last_date text NOT NULL DEFAULT '', created_at timestamptz NOT NULL, updated_at timestamptz NOT NULL
);
CREATE TABLE deliveries(
 id bigserial PRIMARY KEY, report_id bigint REFERENCES reports(id) NOT NULL, revision bigint NOT NULL, user_id bigint REFERENCES users(id) NOT NULL, user_revision bigint NOT NULL,
 day text NOT NULL, status text NOT NULL CHECK(status IN('queued','running','done','denied','failed')), detail text NOT NULL DEFAULT '', result text NOT NULL DEFAULT '',
 attempts int NOT NULL DEFAULT 0, retry_at timestamptz, created_at timestamptz NOT NULL, updated_at timestamptz NOT NULL,
 UNIQUE(report_id,revision,user_id,day)
);
CREATE INDEX delivery_for_user ON deliveries(user_id,id DESC);
CREATE INDEX delivery_queued ON deliveries(status,retry_at);
CREATE TABLE tasks (
 id bigserial PRIMARY KEY, title text NOT NULL, owner_id bigint REFERENCES users(id) NOT NULL, assignee_id bigint REFERENCES users(id) NOT NULL, dept text NOT NULL,
 body text NOT NULL, result text NOT NULL DEFAULT '', comment text NOT NULL DEFAULT '', stage text NOT NULL CHECK(stage IN ('open','review','approved','returned','canceled')), revision bigint NOT NULL DEFAULT 1,
 created_at timestamptz NOT NULL, updated_at timestamptz NOT NULL
);
CREATE INDEX tasks_assignee ON tasks(assignee_id,stage);
CREATE TABLE task_events(
 id bigserial PRIMARY KEY, task_id bigint REFERENCES tasks(id) NOT NULL, revision bigint NOT NULL, actor_id bigint REFERENCES users(id) NOT NULL,
 body text NOT NULL, action text NOT NULL, created_at timestamptz NOT NULL, UNIQUE(task_id,revision)
);
