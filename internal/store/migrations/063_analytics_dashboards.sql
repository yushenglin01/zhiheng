SET LOCAL lock_timeout = '5s';
-- Personal definitions only. Values, model conversations and credentials
-- stay out of this table. Each read is bound to the current user's grants.
CREATE TABLE analytics_dashboards (
  id bigserial PRIMARY KEY,
  owner_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  revision bigint NOT NULL,
  generation bigint NOT NULL DEFAULT 1 CHECK (generation > 0),
  definition text NOT NULL CHECK (octet_length(definition) BETWEEN 2 AND 131072),
  rolling boolean NOT NULL DEFAULT false,
  created_at timestamptz NOT NULL,
  updated_at timestamptz NOT NULL
);
CREATE INDEX analytics_dashboards_owner ON analytics_dashboards(owner_id, revision, updated_at DESC, id DESC);
