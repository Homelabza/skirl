#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-only
#
# A disposable machine for docs/install.md (test/installbox/Dockerfile): CI's
# install job follows the guide in here, so a permanent runner keeps none of
# its apt packages, systemd units, users, /etc/hosts lines, test CA or ports.
#
#   test/installbox/run.sh start          build and start the box: its own
#                                         systemd and Docker, the Skirl image
#                                         loaded under the names the docs
#                                         give it, docs/ and deploy/ in /src
#   test/installbox/run.sh path NAME …    follow a path of the guide as the
#                                         reader, with scripts/installguide's
#                                         arguments (-replace …)
#   test/installbox/run.sh load IMAGE…    give the box images from the host
#                                         (pulled there first, where a
#                                         permanent runner keeps them)
#   test/installbox/run.sh reader CMD     a shell command as the reader
#   test/installbox/run.sh root CMD       a shell command as root
#   test/installbox/run.sh port           the host address of the box's 8080
#   test/installbox/run.sh stop           delete the box and its volumes
#   test/installbox/run.sh names          the Skirl images start loads (it
#                                         checks them first, as below)
#
# Nothing is published while a change is tested, so the job builds Skirl's
# image under the names VERSION gives the docs (go run ./scripts/release
# doc-images: a pre-release's own version; 1 and the version from 1.0.0
# on), and start gives the box exactly those. Every Skirl image the README,
# deploy/ and docs/install.md name must be one of them, and the box cannot
# reach GitHub or its registry, so a path that names anything else fails
# instead of fetching a published one.
#
# The box is named skirl-installbox$SKIRL_E2E_ID; scripts/ci/cleanup.sh
# removes it too. Needs Docker that may run privileged containers, and Go.
# SKIRL_INSTALLBOX_APT_SECONDS raises the time its build gives apt (120 s,
# test/installbox/Dockerfile) on a link slower than CI's.
set -euo pipefail
cd "$(dirname "$0")/../.."
BOX="skirl-installbox${SKIRL_E2E_ID:-}"
IMAGE=skirl-installbox:ci

# -i: a command may read what is piped to it (a tar of the release).
reader() { docker exec -i -u reader -e USER=reader -e HOME=/home/reader -w /home/reader "$BOX" bash -c "$1"; }

# images: the names VERSION gives Skirl's image, each built on this
# machine, and every one the README, deploy/ and docs/install.md name.
images() {
  mapfile -t images < <(go run ./scripts/release doc-images)
  [ "${#images[@]}" -gt 0 ] || { echo "installbox: scripts/release doc-images named no image" >&2; exit 1; }
  for image in "${images[@]}"; do
    docker image inspect "$image" >/dev/null 2>&1 || { echo "::error::installbox: build $image first (the name VERSION gives the docs)" >&2; exit 1; }
  done
  named=$(grep -rhoE 'ghcr\.io/homelabza/skirl:[0-9A-Za-z_]([0-9A-Za-z._-]*[0-9A-Za-z_])?' README.md deploy docs/install.md | sort -u)
  others=$(grep -vxF -f <(printf '%s\n' "${images[@]}") <<<"$named" || true)
  if [ -n "$others" ]; then
    echo "::error::the docs name Skirl images this job did not build (it builds ${images[*]}, from VERSION):" >&2
    sed 's/^/  /' <<<"$others" >&2
    echo "run: go run ./scripts/release install-docs" >&2
    exit 1
  fi
}

case "${1:-}" in
names)
  images
  printf '%s\n' "${images[@]}"
  ;;
start)
  images
  docker rm -f -v "$BOX" >/dev/null 2>&1 || true
  # Every step's output and time, so a build that fails or hangs shows
  # where (apt's own lines when the mirrors do not answer; the Dockerfile
  # bounds apt's time, APT_SECONDS).
  docker build --progress=plain ${SKIRL_INSTALLBOX_APT_SECONDS:+--build-arg APT_SECONDS="$SKIRL_INSTALLBOX_APT_SECONDS"} \
    -t "$IMAGE" test/installbox
  # Privileged, with a cgroup namespace of its own: systemd runs as init and
  # the box's Docker daemon can run containers. /var/lib/docker and
  # /var/lib/containerd (its image store) are volumes of their own (an
  # overlay cannot sit on the box's overlay), deleted with the box. Only
  # the box's 8080 is published, on the loopback.
  docker run -d --name "$BOX" --hostname installbox --privileged --cgroupns=private \
    --tmpfs /run --tmpfs /run/lock -v /var/lib/docker -v /var/lib/containerd -p 127.0.0.1::8080 "$IMAGE" >/dev/null
  for _ in $(seq 1 60); do
    docker exec "$BOX" docker info >/dev/null 2>&1 && break
    sleep 1
  done
  docker exec "$BOX" docker info >/dev/null
  arch=$(docker exec "$BOX" dpkg --print-architecture)
  tmp=$(mktemp -d)
  CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -o "$tmp/installguide" ./scripts/installguide
  docker cp "$tmp/installguide" "$BOX:/usr/local/bin/installguide"
  rm -rf "$tmp"
  docker exec "$BOX" mkdir -p /src
  tar -cf - docs deploy README.md | docker exec -i "$BOX" tar -xf - -C /src --no-same-owner
  docker exec "$BOX" chmod -R a+rX /src # the reader reads it, whatever the host's modes
  docker save "${images[@]}" | docker exec -i "$BOX" docker load -q
  # What a path fetches from GitHub (a release download, Skirl's image)
  # the job provides; asked of GitHub instead, it fails.
  docker exec "$BOX" sh -c 'for h in ghcr.io github.com raw.githubusercontent.com; do echo "127.0.0.1 $h"; done >> /etc/hosts'
  echo "installbox: $BOX is up ($arch), with ${images[*]}"
  ;;
path)
  name=$2
  shift 2
  args=()
  for a in "$@"; do args+=("$(printf '%q' "$a")"); done
  reader "installguide -page /src/docs/install.md -path $name ${args[*]}"
  ;;
load)
  shift
  for image in "$@"; do
    docker image inspect "$image" >/dev/null 2>&1 || docker pull -q "$image" >/dev/null
  done
  docker save "$@" | docker exec -i "$BOX" docker load -q
  ;;
reader)
  reader "$2"
  ;;
root)
  docker exec -i "$BOX" bash -c "$2"
  ;;
port)
  docker port "$BOX" 8080/tcp | head -1
  ;;
stop)
  docker rm -f -v "$BOX" >/dev/null 2>&1 || true
  ;;
*)
  echo "usage: $0 start|path NAME [args]|load IMAGE...|reader CMD|root CMD|port|stop|names" >&2
  exit 2
  ;;
esac
