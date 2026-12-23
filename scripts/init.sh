#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
mode="${1:-production}"
case "$mode" in demo|production) ;; *) echo "usage: scripts/init.sh [demo|production]" >&2; exit 2;; esac
if [ -e .env ] || [ -e secrets/services.json ]; then
  echo "Existing instance configuration is protected. Use a fresh directory for a new instance." >&2
  exit 1
fi
umask 077
mkdir -p secrets
chmod 700 secrets
secret() { openssl rand -hex "$1"; }
project="zhiheng-$mode"
images=
# A fresh source checkout shares neither the legacy fallback tags nor a
# previous installation's Compose project. Fixed release files need no Python.
if [ -f scripts/dist_config.py ] && [ -f go.mod ] && [ ! -f images.lock ]; then
  images=$(python3 -B scripts/dist_config.py)
  project="zhiheng-src-$mode-$(secret 6)"
fi
rootpw=$(secret 32)
dbpw=$(secret 32)
pw=$(secret 12)
key=$(secret 48)
printf '{}\n' > secrets/services.json
# The enclosing directory is owner only. Only the one file is mounted read-only for UID 65532.
chmod 644 secrets/services.json
cat >.env <<ENV
COMPOSE_PROJECT_NAME=$project
ZH_MODE=$mode
ZH_NETWORK_MODE=intranet
ZH_BIND=127.0.0.1
ZH_PORT=8710
ZH_PUBLIC_URL=http://127.0.0.1:8710
ZH_BACK_PREFIX=172.29.237
ZH_DB_ROOT_PASSWORD=$rootpw
ZH_DB_PASSWORD=$dbpw
ZH_ADMIN_PASSWORD=$pw
ZH_SECRET=$key
ENV
if [ -n "$images" ]; then
  printf '%s\n' "$images" >>.env
fi
echo "Created $mode configuration. Keep .env and secrets/ private."
if [ "$mode" = "production" ];then echo 'Use admin and ZH_ADMIN_PASSWORD in .env. First login requires a password change.';fi
