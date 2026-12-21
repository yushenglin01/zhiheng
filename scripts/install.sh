#!/bin/sh
# For a new local server. Production customization can be done in stages
# using load.sh, init.sh, then start.sh instead.
set -eu
cd "$(dirname "$0")/.."
. ./scripts/common.sh
mode=${1:-production}
case "$mode" in production|demo) ;; *) fail 'usage: scripts/install.sh [production|demo]' ;; esac
[ ! -e .env ] && [ ! -e secrets/services.json ] || fail 'Existing configuration protected. Use scripts/start.sh to restart.'
command -v openssl >/dev/null || fail 'OpenSSL is required to generate initial credentials'
sh scripts/load.sh
sh scripts/init.sh "$mode"
sh scripts/start.sh
