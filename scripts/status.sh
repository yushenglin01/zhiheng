#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
. ./scripts/common.sh
require_install
docker compose ps
docker compose exec -T app /platform version
docker compose exec -T db psql -X -U bootstrap -d zhiheng -v ON_ERROR_STOP=1 -c "
SELECT name,installed_at FROM schema_versions ORDER BY name;
SELECT count(*) AS sources,count(*) FILTER (WHERE current_id>0) AS published FROM sources;
SELECT phase,count(*) FROM releases GROUP BY phase;
SELECT status,count(*) FROM deliveries GROUP BY status;
SELECT pg_size_pretty(pg_database_size(current_database())) AS database_size;"
# Inspect the default schema and provisioned workspace schemas, even if a
# workspace is disabled. Do not print login names, prompts or delivery payloads.
docker compose exec -T db psql -X -q -U bootstrap -d zhiheng -v ON_ERROR_STOP=1 <<'SQL'
BEGIN READ ONLY;
SET LOCAL statement_timeout='8s';
SELECT format($checks$
  SELECT %1$L AS workspace,
    (SELECT count(*) FROM %1$I.schema_versions) AS migrations,
    (SELECT count(*) FROM %1$I.sources WHERE current_id>0) AS published,
    (SELECT count(*) FROM %1$I.ai_runs WHERE state IN ('pending','running','queued')) AS agent_pending,
    (SELECT count(*) FROM %1$I.ai_flow_runs WHERE state IN ('running','queued','delivering','review')) AS flow_pending,
    (SELECT count(*) FROM %1$I.dev_outbox WHERE state IN ('queued','sending')) AS hook_pending,
    (SELECT count(*) FROM %1$I.im_messages WHERE state IN ('waiting','queued','sending')) AS reply_pending,
    (SELECT count(*) FROM %1$I.content_posts WHERE state='scheduled') AS post_scheduled,
    (SELECT count(*) FROM %1$I.content_posts WHERE state='blocked') AS post_blocked
$checks$,nspname)
FROM pg_catalog.pg_namespace
WHERE (nspname='public' OR (nspname~'^zh_space_[1-8]$'
  AND pg_catalog.obj_description(oid,'pg_namespace')='zhiheng workspace slot'))
  AND to_regclass(format('%I.content_posts',nspname)) IS NOT NULL
ORDER BY nspname
\gexec
COMMIT;
SQL
docker compose exec -T app /platform health ready
printf 'Ready · %s\n' "$(setting ZH_PUBLIC_URL)"
