SET LOCAL lock_timeout='5s';
ALTER TABLE workspaces ADD COLUMN retired_at timestamptz,
 ADD CONSTRAINT workspace_retired_disabled CHECK(retired_at IS NULL OR NOT enabled);
