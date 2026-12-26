SET LOCAL lock_timeout = '5s';

-- One opt-in rule per saved metric. An edit invalidates any in-flight
-- evaluation by incrementing version; attempt fences expired worker leases.
CREATE TABLE analytics_monitors (
  id bigserial PRIMARY KEY,
  dashboard_id bigint NOT NULL REFERENCES analytics_dashboards(id) ON DELETE CASCADE,
  owner_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  revision bigint NOT NULL, generation bigint NOT NULL,
  metric text NOT NULL CHECK (length(metric) BETWEEN 1 AND 120),
  policy text NOT NULL CHECK (octet_length(policy) BETWEEN 2 AND 2048),
  schedule text NOT NULL DEFAULT '' CHECK (schedule='' OR schedule ~ '^([01][0-9]|2[0-3]):[0-5][0-9]$'),
  assignee_id bigint REFERENCES users(id), assignee_revision bigint NOT NULL DEFAULT 0,
  version bigint NOT NULL DEFAULT 1 CHECK(version>0),
  enabled boolean NOT NULL, next_run_at timestamptz NOT NULL,
  attempt bigint NOT NULL DEFAULT 0, lease_until timestamptz,
  last_run_at timestamptz, last_error text NOT NULL DEFAULT '',
  last_key text NOT NULL DEFAULT '', last_status text NOT NULL DEFAULT '',
  active_since timestamptz, acknowledged_at timestamptz,
  task_id bigint REFERENCES tasks(id),
  created_at timestamptz NOT NULL, updated_at timestamptz NOT NULL,
  UNIQUE(dashboard_id,metric),
  CHECK ((assignee_id IS NULL)=(assignee_revision=0) AND assignee_id IS DISTINCT FROM owner_id)
);
CREATE INDEX analytics_monitors_owner ON analytics_monitors(owner_id,revision,id DESC);
CREATE INDEX analytics_monitors_due ON analytics_monitors(next_run_at,id) WHERE enabled;
CREATE INDEX analytics_monitors_assignee ON analytics_monitors(assignee_id) WHERE assignee_id IS NOT NULL;
CREATE INDEX analytics_monitors_task ON analytics_monitors(task_id) WHERE task_id IS NOT NULL;

-- The timeline stores the release tuple, rule identity and signal kinds
-- only. No query result, model conversation or credential is copied here.
CREATE TABLE analytics_checks (
  id bigserial PRIMARY KEY, monitor_id bigint NOT NULL REFERENCES analytics_monitors(id) ON DELETE CASCADE,
  fingerprint text NOT NULL CHECK(octet_length(fingerprint) BETWEEN 1 AND 128),
  sources text NOT NULL, from_day text NOT NULL, to_day text NOT NULL,
  status text NOT NULL CHECK (status IN ('normal','alert','watch','insufficient')),
  signals text NOT NULL DEFAULT '', recovered boolean NOT NULL DEFAULT false,
  mode text NOT NULL CHECK (mode IN ('worker','manual')),
  dispatch text NOT NULL DEFAULT '', task_id bigint REFERENCES tasks(id),
  created_at timestamptz NOT NULL,
  UNIQUE(monitor_id,fingerprint)
);
CREATE INDEX analytics_checks_recent ON analytics_checks(monitor_id,id DESC);
CREATE INDEX analytics_checks_task ON analytics_checks(task_id) WHERE task_id IS NOT NULL;

-- A task remains reviewable after its rule is removed, subject to the
-- viewer's current grants and the exact pinned publications.
CREATE TABLE analytics_followups (
  task_id bigint PRIMARY KEY REFERENCES tasks(id) ON DELETE CASCADE,
  owner_revision bigint NOT NULL, assignee_revision bigint NOT NULL,
  definition text NOT NULL CHECK(octet_length(definition) BETWEEN 2 AND 131072),
  policy text NOT NULL CHECK(octet_length(policy) BETWEEN 2 AND 2048)
);
