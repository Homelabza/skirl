#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-only
#
# docs/help/backup.md's backup and restore in Docker, followed as written on
# a Linux machine (docs/specs/T3.md, section H), the chown step included.
# The page marks the commands (<!-- path: docker-backup --> and
# docker-restore) and scripts/installguide runs them, unchanged, against a
# real container of the image the page names: the name VERSION gives it
# (go run ./scripts/release doc-images), which the job builds. It stops
# first if the page names any other of Skirl's images, which would be
# fetched from the registry instead of being the one the job built.
#
# What the page takes for granted is set up first: a container named skirl,
# as the install guide makes it, holding a person, a topic and a message
# with a file. The page's commands run in a folder only its owner may open
# (0750, as a home folder is on Ubuntu). Between the backup and the restore
# a person is added and a message sent; after the restore both are gone and
# the message and its file from before are back.
#
#   bash scripts/ci/docker-restore.sh
#
# It needs Docker, curl and sudo (the page's chown); it installs nothing.
# The container and its volume are named skirl… (scripts/ci/cleanup.sh
# removes them too), and its folder goes at the end, whatever happened.
set -euo pipefail

root=$(cd "$(dirname "$0")/../.." && pwd)
port=18600
base="http://127.0.0.1:$port"
for cmd in docker curl sudo go; do
  command -v "$cmd" >/dev/null || { echo "::error::docker-restore needs $cmd"; exit 1; }
done
mapfile -t images < <(cd "$root" && go run ./scripts/release doc-images)
image=${images[0]:?scripts/release doc-images named no image}
for i in "${images[@]}"; do
  docker image inspect "$i" >/dev/null || { echo "::error::build $i first (the name VERSION gives the page)"; exit 1; }
done
others=$(grep -ohE 'ghcr\.io/homelabza/skirl:[0-9A-Za-z_]([0-9A-Za-z._-]*[0-9A-Za-z_])?' "$root/docs/help/backup.md" | sort -u | grep -vxF -f <(printf '%s\n' "${images[@]}") || true)
[ -z "$others" ] || { echo "::error::docs/help/backup.md names $others, not what VERSION gives (${images[*]}): run go run ./scripts/release install-docs"; exit 1; }
had_busybox=false
docker image inspect busybox:1.37 >/dev/null 2>&1 && had_busybox=true

work=$(mktemp -d "${RUNNER_TEMP:-/tmp}/skirl-restore.XXXXXX")
cleanup() {
  docker rm -f -v skirl >/dev/null 2>&1 || true
  docker volume rm -f skirl-restore-data >/dev/null 2>&1 || true
  $had_busybox || docker image rm -f busybox:1.37 >/dev/null 2>&1 || true
  sudo rm -rf "$work"
}
trap cleanup EXIT
go build -C "$root" -o "$work/installguide" ./scripts/installguide
reader="$work/reader"
mkdir -m 0750 "$reader"
cd "$reader"

healthy() {
  for _ in $(seq 1 120); do
    [ "$(docker inspect -f '{{.State.Health.Status}}' skirl 2>/dev/null)" = healthy ] && return 0
    sleep 1
  done
  docker logs skirl | tail -20
  echo "::error::the container did not become healthy"
  return 1
}
messages() { curl -fsS -H "Authorization: Bearer $token" "$base/backups/json?poll=1"; }
users() { docker exec skirl /skirl user list | awk 'NR > 1 { print $1 }' | sort | tr '\n' ' '; }

echo "== a running Skirl, as the install guide leaves it, with a message and a file"
docker rm -f -v skirl >/dev/null 2>&1 || true
docker run -d --name skirl -v skirl-restore-data:/data -p "127.0.0.1:$port:8080" "$image" >/dev/null
healthy
printf '%s\n' "$(head -c 18 /dev/urandom | base64)" | docker exec -i skirl /skirl user add --admin --password-stdin ops >/dev/null
token=$(docker exec skirl /skirl token create ops --name restore-test --read --publish)
printf 'pve-01 → offsite. 14 VMs, no errors.\n' >"$work/report.txt"
curl -fsS -o /dev/null -H "Authorization: Bearer $token" -H "Filename: report.txt" -H "Title: Before the backup" -T "$work/report.txt" "$base/backups"

echo "== docs/help/backup.md: making a backup in Docker"
"$work/installguide" -page "$root/docs/help/backup.md" -path docker-backup
[ -f skirl-2026-12-01.tar.gz ] || { echo "::error::no backup in the folder"; exit 1; }
ls -ln skirl-2026-12-01.tar.gz
# The page's chown is needed: as copied out, the container's user cannot read it.
if docker run --rm --entrypoint /skirl -v "$PWD/skirl-2026-12-01.tar.gz":/restore/skirl-2026-12-01.tar.gz:ro "$image" \
  restore --data-dir /tmp/skirl-check /restore/skirl-2026-12-01.tar.gz >/dev/null 2>&1; then
  echo "::warning::the container read the backup before the chown step: the page's chown is not needed here"
fi

echo "== after the backup: a person added and a message sent, which the restore undoes"
printf '%s\n' "$(head -c 18 /dev/urandom | base64)" | docker exec -i skirl /skirl user add --password-stdin after-backup >/dev/null
curl -fsS -o /dev/null -H "Authorization: Bearer $token" -H "Title: After the backup" -d "lost by the restore" "$base/backups"
[ "$(users)" = "after-backup ops " ] || { echo "::error::users before the restore: $(users)"; exit 1; }

echo "== docs/help/backup.md: restoring in Docker, and checking the backup"
"$work/installguide" -page "$root/docs/help/backup.md" -path docker-restore
healthy

echo "== what the restore brought back"
[ "$(users)" = "ops " ] || { echo "::error::users after the restore: $(users), want ops only"; exit 1; }
got=$(messages)
grep -q '"title":"Before the backup"' <<<"$got" || { echo "::error::the message from before the backup is missing: $got"; exit 1; }
if grep -q 'After the backup' <<<"$got"; then echo "::error::the message sent after the backup is still there"; exit 1; fi
url=$(grep -o '"url":"[^"]*/file/[^"]*"' <<<"$got" | head -1 | cut -d'"' -f4)
[ -n "$url" ] || { echo "::error::the message has no file: $got"; exit 1; }
# The topic is private: its file goes to a reader of it (SEC3 AUTHZ7).
curl -fsS -o "$work/back.txt" -H "Authorization: Bearer $token" "$url"
cmp -s "$work/report.txt" "$work/back.txt" || { echo "::error::the file came back different"; exit 1; }
echo "docker-restore: the page's backup and restore in Docker, as written: the people, the message and its file are as they were at the backup"
