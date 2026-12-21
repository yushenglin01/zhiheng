#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
. ./scripts/common.sh
require_install
docker compose up -d --pull never --wait db
prepare_workspace_store
docker compose up -d --pull never
check_ready
printf 'ZhiHeng ready at %s (%s)\n' "$(setting ZH_PUBLIC_URL)" "$(setting ZH_MODE)"
