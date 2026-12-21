#!/bin/sh
# Verify local files before loading anything into Docker.
set -eu
cd "$(dirname "$0")/.."
. ./scripts/common.sh
[ -f SHA256SUMS ] && [ -f images.tar ] && [ -f images.lock ] || fail 'Run in an extracted ZhiHeng offline release'
sha256_file -c SHA256SUMS >/dev/null || fail 'Offline bundle checksum verification failed'
printf 'Bundle verified · linux/amd64\n'
case "${1:-}" in
 --files) exit 0;;
 '') ;;
 *) fail 'Usage: scripts/verify.sh [--files]' ;;
esac
check_arch
docker compose version >/dev/null || fail 'Docker Compose v2 is required'
printf 'Server is ready for offline image import\n'
