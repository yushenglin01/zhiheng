#!/bin/sh
# Build on a connected build host only. No compose stack or secrets are required.
set -eu
cd "$(dirname "$0")/.."
arch=amd64
[ "${1:-amd64}" = amd64 ] || { echo 'The release target is linux/amd64' >&2; exit 2; }
pgdigest=e36f9d7e8a6e720033ec2c0e2592d0bcbdd805a9dc76f03345ff107388c4af79
case "${2:-all}" in
 all|deps)
  ref="postgres@sha256:$pgdigest"
  if ! docker image inspect "$ref" >/dev/null 2>&1;then
    docker pull --platform "linux/$arch" "$ref"
  fi
  [ "$(docker image inspect --format '{{.Architecture}}' "$ref")" = "$arch" ]
  docker tag "$ref" "zhiheng-pg:18.7-$arch"
  ;;
 app) ;;
 *) exit 2;;
esac
if [ "${2:-}" = deps ];then exit 0;fi
if [ "${2:-}" = app ]; then
 scripts/build.sh "$arch" app-only
else
 scripts/build.sh "$arch"
fi
# Keep the offline platform binary reproducible from source.zip without .git.
revision=
if [ -e .git ] && revision=$(git rev-parse --verify HEAD 2>/dev/null); then
  if [ -n "$(git status --porcelain)" ]; then revision="$revision+dirty"; fi
fi
docker buildx build --platform "linux/$arch" --load --provenance=false --build-arg "ZH_IMAGE_REVISION=$revision" -f deploy/App.Dockerfile -t "zhiheng-platform:1.4.0-$arch" .
if [ "${2:-}" != app ];then
 docker buildx build --platform "linux/$arch" --load --provenance=false -f deploy/Rill.Dockerfile -t "zhiheng-runtime:0.93.7-$arch" .
fi
