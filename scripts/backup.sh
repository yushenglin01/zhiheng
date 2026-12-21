#!/bin/sh
# Consistent database snapshot, excluding live browser sessions. Copy .env
# and secrets/services.json to a different, protected key escrow location.
set -eu
cd "$(dirname "$0")/.."
. ./scripts/common.sh
require_install
dir="${1:-backups}"
mkdir -p "$dir"
dest=$(mktemp -d "$dir/zhiheng-$(date -u +%Y%m%dT%H%M%SZ)-XXXXXX")
docker compose exec -T db pg_dump -U bootstrap -d zhiheng -Fc --exclude-table-data=public.sessions --exclude-table-data='zh_space_*.sessions' >"$dest/zhiheng.dump"
docker compose exec -T db pg_restore --list <"$dest/zhiheng.dump" >/dev/null
setting ZH_MODE >"$dest/mode"
key_id >"$dest/key-id"
docker compose exec -T app /platform version >"$dest/version"
docker compose exec -T db psql -X -U bootstrap -d zhiheng -Atc 'SHOW server_version;' >"$dest/postgres-version"
(cd "$dest"; sha256_file zhiheng.dump mode key-id version postgres-version >SHA256SUMS)
printf '%s\n' "$dest"
