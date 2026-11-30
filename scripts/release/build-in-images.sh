#!/bin/sh
# SPDX-License-Identifier: AGPL-3.0-only
#
# The release's archives and SHA256SUMS, as .github/workflows/release.yml
# builds them: from the commit itself (git archive, so nothing in the working
# tree counts), the web app in the Dockerfile's Node image and the binaries in
# its Go image, both pinned by digest (SEC1 CI4), named by the commit's time
# (SOURCE_DATE_EPOCH, CI7). Nothing is cached: npm ci and the Go modules
# start empty each time. The release runs it twice and compares the two
# SHA256SUMS; at a release's tag it gives that release's files.
#
#   scripts/release/build-in-images.sh VERSION OUT
#
# It needs git and Docker; it writes only OUT, as the user running it.
set -eu

[ $# -eq 2 ] || { echo "usage: $0 VERSION OUT" >&2; exit 2; }
version=$1
root=$(cd "$(dirname "$0")/../.." && pwd)
mkdir -p "$2"
out=$(cd "$2" && pwd)
cd "$root"

# The image of a stage of the Dockerfile: FROM [--platform=…] IMAGE AS NAME.
stage() { awk -v s="$1" '$1 == "FROM" && $(NF-1) == "AS" && $NF == s { print $(NF-2) }' Dockerfile; }
node_image=$(stage web)
go_image=$(stage build)
for i in "$node_image" "$go_image"; do
  case "$i" in
    *:*@sha256:*) ;;
    *) echo "build-in-images: the Dockerfile's web and build stages must be FROM tag@sha256:digest, not \"$i\"" >&2; exit 1 ;;
  esac
done

commit=$(git rev-parse --short=12 HEAD)
epoch=$(git log -1 --format=%ct HEAD)
tmp=$(mktemp -d "${RUNNER_TEMP:-${TMPDIR:-/tmp}}/skirl-release.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
git archive --format=tar -o "$tmp/src.tar" HEAD
user="$(id -u):$(id -g)"

echo "build-in-images: $version from $commit, web app in $node_image" >&2
docker run --rm --user "$user" -v "$tmp:/in" \
  -e HOME=/tmp -e npm_config_cache=/tmp/npm -e SOURCE_DATE_EPOCH="$epoch" \
  "$node_image" sh -euc '
    mkdir /tmp/src && tar -xf /in/src.tar -C /tmp/src && cd /tmp/src/web
    npm ci --no-audit --no-fund >&2
    npm run build >&2
    tar -cf /in/dist.tar dist'

echo "build-in-images: binaries in $go_image" >&2
docker run --rm --user "$user" -v "$tmp:/in:ro" -v "$out:/out" \
  -e HOME=/tmp -e GOPATH=/tmp/go -e GOCACHE=/tmp/gocache -e GOTOOLCHAIN=local \
  -e CGO_ENABLED=0 -e SKIRL_COMMIT="$commit" -e SOURCE_DATE_EPOCH="$epoch" -e VERSION="$version" \
  "$go_image" sh -euc '
    mkdir /tmp/src && tar -xf /in/src.tar -C /tmp/src && tar -xf /in/dist.tar -C /tmp/src/web
    cd /tmp/src && go run ./scripts/release build "$VERSION" /tmp/out >&2
    cp -R /tmp/out/. /out/'
