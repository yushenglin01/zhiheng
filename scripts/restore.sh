#!/bin/sh
# Never overwrites data. Use a new directory with its own project name, port, subnet and empty database.
set -eu
[ "$#" -eq 1 ] || { echo 'usage: scripts/restore.sh /path/to/backup' >&2; exit 2; }
src=$(cd "$1" && pwd -P)
cd "$(dirname "$0")/.."
. ./scripts/common.sh
require_install
[ -f "$src/SHA256SUMS" ] || fail 'Not a completed backup'
(cd "$src"; sha256_file -c SHA256SUMS)
[ "$(cat "$src/mode")" = "$(setting ZH_MODE)" ] || fail 'Backup mode and installation mode do not match'
[ "$(cat "$src/key-id")" = "$(key_id)" ] || fail 'Wrong ZH_SECRET. Recover the original key from escrow.'
[ -z "$(docker compose ps -q app rill)" ] || fail 'Restore requires a separate, unused installation'
docker compose up -d --pull never --wait db
count=$(docker compose exec -T db psql -X -U bootstrap -d zhiheng -At -v ON_ERROR_STOP=1 -c "SELECT count(*) FROM pg_class WHERE relnamespace='public'::regnamespace")
[ "$count" = 0 ] || fail 'Database is not empty. Restore into another installation.'
dump_major=$(cut -d. -f1 <"$src/postgres-version")
db_major=$(docker compose exec -T db psql -X -U bootstrap -d zhiheng -Atc 'SHOW server_version;' | cut -d. -f1)
[ "$db_major" = "$dump_major" ] || fail 'Restore with the matching PostgreSQL major version first'
docker compose exec -T db pg_restore -U bootstrap -d zhiheng --exit-on-error --single-transaction <"$src/zhiheng.dump"
# The isolated target must not resurrect bearer credentials revoked after
# the snapshot, or automatically redeliver its pending external notifications.
docker compose exec -T db psql -X -q -U bootstrap -d zhiheng -v ON_ERROR_STOP=1 <<'SQL'
DO $recovery$
DECLARE ns text;
BEGIN
 FOR ns IN SELECT nspname FROM pg_namespace WHERE nspname='public' OR
 (nspname~'^zh_space_[1-8]$' AND pg_catalog.obj_description(oid,'pg_namespace')='zhiheng workspace slot')
 LOOP
   IF to_regclass(format('%I.ai_flows',ns)) IS NOT NULL THEN
     EXECUTE format('UPDATE %I.ai_flows SET hook_hash='''',revision=revision+1,updated_at=now() WHERE hook_hash<>''''',ns);
   END IF;
   IF to_regclass(format('%I.ai_triggers',ns)) IS NOT NULL THEN
     EXECUTE format('UPDATE %I.ai_triggers SET secret_hash='''',revision=revision+1,updated_at=now() WHERE secret_hash<>''''',ns);
   END IF;
   IF to_regclass(format('%I.content_posts',ns)) IS NOT NULL THEN
     EXECUTE format($content$
       WITH changed AS (
         UPDATE %1$I.content_posts SET state='blocked',updated_at=now(),revision=revision+1,detail='恢复后需重新提交审核'
         WHERE state IN ('pending','scheduled') RETURNING *
       ), versions AS (
         INSERT INTO %1$I.content_versions(post_id,revision,actor_id,action,state,detail,spec,scheduled_at)
           SELECT id,revision,owner_id,'recovery',state,detail,spec,scheduled_at FROM changed RETURNING id,spec
       ) INSERT INTO %1$I.content_illustrations(version_id,image_id)
           SELECT v.id,(asset->>'id')::bigint FROM versions v
           CROSS JOIN LATERAL jsonb_array_elements(v.spec->'images') AS asset
     $content$,ns);
   END IF;
   IF to_regclass(format('%I.embed_grants',ns)) IS NOT NULL THEN
     EXECUTE format('UPDATE %I.embed_grants SET revoked_at=now() WHERE revoked_at IS NULL',ns);
     EXECUTE format('UPDATE %I.ai_runs SET state=''cancelled'',ended_at=now(),updated_at=now(),detail=''恢复后嵌入授权失效'' WHERE embed_id IS NOT NULL AND state IN (''queued'',''pending'',''running'')',ns);
   END IF;
   IF to_regclass(format('%I.im_links',ns)) IS NOT NULL THEN
     EXECUTE format('UPDATE %I.ai_runs SET state=''cancelled'',ended_at=now(),updated_at=now(),detail=''恢复后私聊失效'' WHERE delegation IN (''ai:channel:link'',''ai:channel:reply'') AND state IN (''queued'',''pending'',''running'')',ns);
     EXECUTE format('UPDATE %I.im_links SET enabled=false,remote_user='''',code_digest='''' WHERE enabled',ns);
     EXECUTE format('UPDATE %I.im_messages SET state=''blocked'',updated_at=now() WHERE state IN (''waiting'',''queued'',''sending'')',ns);
   END IF;
   IF to_regclass(format('%I.telemetry_policy',ns)) IS NOT NULL THEN
     EXECUTE format('UPDATE %I.telemetry_policy SET enabled=false,checked_at=NULL,since=NULL,revision=revision+1',ns);
   END IF;
   IF to_regclass(format('%I.dev_tokens',ns)) IS NOT NULL THEN
     EXECUTE format('UPDATE %I.dev_tokens SET revoked_at=now() WHERE revoked_at IS NULL',ns);
     EXECUTE format('UPDATE %I.dev_subscriptions SET enabled=false WHERE enabled',ns);
     EXECUTE format('UPDATE %I.dev_outbox SET state=''cancelled'',updated_at=now() WHERE state IN (''queued'',''sending'')',ns);
     EXECUTE format('UPDATE %I.ai_runs SET state=''cancelled'',ended_at=now(),updated_at=now(),detail=''恢复后令牌失效'' WHERE token_id IS NOT NULL AND state IN (''queued'',''pending'',''running'')',ns);
   END IF;
 END LOOP;
END $recovery$;
SQL
printf 'After review, reissue personal and inbound tokens, pair channels, authorize portals, enable required webhooks and resubmit pending publications.\n'
printf 'Database restored. Verify services.json and firewall rules before starting the app.\n'
