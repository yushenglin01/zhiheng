#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
. ./scripts/common.sh
sh scripts/verify.sh
# Do not move a tag already used by a different deployment.
while read -r tag id; do
    existing=$(docker image inspect --format '{{.Id}}' "$tag" 2>/dev/null || true)
    [ -z "$existing" ] || [ "$existing" = "$id" ] || fail "Local image tag $tag has a different ID. Check the existing installation first."
done <images.lock
docker image load --input images.tar
check_images
echo 'All 3 images match the release. No pull is required.'
