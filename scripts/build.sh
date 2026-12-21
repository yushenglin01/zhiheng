#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
arch=${1:-$(go env GOARCH)}
case "$arch" in arm64|amd64) ;; *) echo "supported: amd64, arm64" >&2;exit 2;;esac
case "$arch" in
 amd64) binary=014bcbf36dd9b07831280252cd15fe9b6786cb0cc347af7f39e49b65a0bd15fc;;
 arm64) binary=3597ea96d60ae75f215598b2d33592e1b8366ccd4f6e9c46fd6c070597b89a82;;
esac
dir="bin/linux_$arch"
mkdir -p bin/empty "$dir"
touch bin/empty/.init
if [ ! -f internal/ui/assets/index.html ] && [ "${ZH_API_ONLY:-}" != 1 ];then echo "Run make ui first" >&2;exit 1;fi
CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -buildvcs=false -tags nomsgpack -trimpath -ldflags="-s -w" -o "$dir/platform" ./cmd/platform
# A clean development check compiles only the platform. No downloads or image changes.
if [ "${2:-}" = app-only ];then exit 0;fi
if [ ! -e "$dir/rill" ];then
 case "$arch" in
 amd64) expected=d80d5bfc9b01a4255984c9c0d9297c8888e28543cca17a5a33999a7c4b811eb4;;
 arm64) expected=f6f359d52a3dbb725f031ff2995766952984dc1966e9e6c657c30c3621578528;;
 esac
 mkdir -p .local/cache
 file=".local/cache/runtime-$arch.zip"
 if [ ! -f "$file" ]; then
   curl -fLSs --max-time 600 "https://cdn.rilldata.com/rill/v0.93.7/rill_linux_$arch.zip" -o "$file.tmp"
   mv "$file.tmp" "$file"
 fi
 if command -v sha256sum >/dev/null; then echo "$expected  $file" | sha256sum -c -;else echo "$expected  $file" | shasum -a 256 -c -;fi
 unzip -oq "$file" rill LICENSE.md -d "$dir"
fi
if command -v sha256sum >/dev/null; then echo "$binary  $dir/rill" | sha256sum -c -
else echo "$binary  $dir/rill" | shasum -a 256 -c -
fi
