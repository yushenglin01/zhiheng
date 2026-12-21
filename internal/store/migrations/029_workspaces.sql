-- The original tables and IDs remain in public. New tenants get their own
-- schema, migration ledger, application pool and Rill instance namespace.
SET LOCAL lock_timeout='5s';
ALTER TABLE users ADD COLUMN space_id bigint NOT NULL DEFAULT 0,
 ADD COLUMN space_role varchar(16) NOT NULL DEFAULT '';
CREATE TABLE workspaces (
 id bigint PRIMARY KEY CHECK(id BETWEEN 1 AND 8),
 name varchar(64) UNIQUE NOT NULL, description varchar(240) NOT NULL DEFAULT '',
 owner_id bigint REFERENCES users(id) NOT NULL, enabled boolean NOT NULL DEFAULT true,
 revision bigint NOT NULL DEFAULT 1, created_at timestamptz NOT NULL DEFAULT now(),updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE workspace_members (
 space_id bigint NOT NULL REFERENCES workspaces(id),user_id bigint NOT NULL REFERENCES users(id),
 seat varchar(16) NOT NULL CHECK(seat IN ('owner','admin','member','viewer','custom')),
 role_ids jsonb NOT NULL DEFAULT '[]' CHECK(jsonb_typeof(role_ids)='array'),
 enabled boolean NOT NULL DEFAULT true, PRIMARY KEY(space_id,user_id)
);
CREATE INDEX workspace_identity ON workspace_members(user_id,space_id) WHERE enabled;
CREATE UNIQUE INDEX workspace_owner ON workspace_members(space_id) WHERE enabled AND seat='owner';

-- Identity changes (including lockout by an administrator) invalidate active
-- tenant work immediately in the same transaction. Credentials are never copied.
CREATE FUNCTION workspace_sync_identity() RETURNS trigger LANGUAGE plpgsql AS $sync$
DECLARE rec record;
BEGIN
 IF TG_TABLE_SCHEMA <> 'public' THEN RETURN NEW; END IF;
 IF (NEW.revision,NEW.dept,NEW.name,NEW.active,NEW.must_change,NEW.login)
    IS NOT DISTINCT FROM (OLD.revision,OLD.dept,OLD.name,OLD.active,OLD.must_change,OLD.login)
   THEN RETURN NEW; END IF;
 FOR rec IN SELECT m.space_id, w.enabled AND m.enabled AS eligible
   FROM public.workspace_members m JOIN public.workspaces w ON m.space_id=w.id
   WHERE m.user_id=NEW.id ORDER BY m.space_id
 LOOP
   EXECUTE format('INSERT INTO %I.org_departments(dept_key,name) VALUES($1,$1) ON CONFLICT(dept_key) DO NOTHING','zh_space_'||rec.space_id) USING NEW.dept;
   EXECUTE format('UPDATE %I.users SET login=$1,name=$2,dept=$3,active=$4,must_change=$5,revision=revision+1,updated_at=now() WHERE id=$6','zh_space_'||rec.space_id)
   USING NEW.login, NEW.name, NEW.dept, NEW.active AND rec.eligible, NEW.must_change, NEW.id;
 END LOOP;
 RETURN NEW;
END $sync$;
CREATE TRIGGER workspace_identity_update AFTER UPDATE OF revision,dept,name,active,must_change,login ON users
 FOR EACH ROW EXECUTE FUNCTION workspace_sync_identity();

