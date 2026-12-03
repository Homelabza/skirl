#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-only
#
# What a CI job leaves behind on the machine, removed. CI may run on the
# Homelabza org's self-hosted runners, which are permanent VMs, not fresh
# machines, so every job calls this before it starts (an earlier run may
# have failed half way) and again at its end, whatever happened:
#
#   bash scripts/ci/cleanup.sh            remove
#   bash scripts/ci/cleanup.sh --check    remove, then fail if anything of
#                                         Skirl's still listens or runs
#
# It touches only what Skirl's jobs make: processes of Skirl's own binaries,
# containers, networks and volumes whose names start with "skirl", the
# images it builds for tests, and the unused volumes made during the job.
# Other repositories' things on a shared runner are left alone. On a GitHub-hosted runner it finds nothing.
set -u

check=false
[ "${1:-}" = --check ] && check=true

# Skirl's processes: the test binaries and a server the e2e suite started.
pkill -f -- 'skirl-e2e serve' 2>/dev/null || true
pkill -f -- 'skirl-posture serve' 2>/dev/null || true
pkill -f -- 'skirl-unfixed serve' 2>/dev/null || true
pkill -f -- 'e2e/serve.mjs' 2>/dev/null || true
pkill -f -- 'http.server 8099' 2>/dev/null || true

if command -v docker >/dev/null 2>&1; then
  ids=$(docker ps -aq --filter 'name=^skirl' 2>/dev/null)
  [ -n "$ids" ] && docker rm -f -v $ids >/dev/null 2>&1
  nets=$(docker network ls -q --filter 'name=^skirl' 2>/dev/null)
  [ -n "$nets" ] && docker network rm $nets >/dev/null 2>&1
  vols=$(docker volume ls -q --filter 'name=^skirl' 2>/dev/null)
  [ -n "$vols" ] && docker volume rm -f $vols >/dev/null 2>&1
  # The images the jobs build (Skirl's under the names VERSION gives the
  # docs, whichever those were: scripts/release doc-images), and earlier
  # builds of Skirl's image left untagged (found by the label every Skirl
  # image carries).
  for image in skirl:dry-run skirl-docker:dry-run skirl-installbox:ci \
    $(docker image ls --format '{{.Repository}}:{{.Tag}}' 2>/dev/null | grep -E '^ghcr\.io/homelabza/skirl(-docker)?:' || true); do
    docker image rm -f "$image" >/dev/null 2>&1 || true
  done
  docker image prune -f --filter 'label=org.opencontainers.image.source=https://github.com/homelabza/skirl' >/dev/null 2>&1 || true
  # A container's anonymous volumes have no name to find them by, and outlive
  # it unless it is removed with -v. A job's first call notes the volumes
  # there are; its last removes those made since that no container uses (a
  # runner runs one job at a time, so they are this job's).
  if [ -n "${RUNNER_TEMP:-}" ]; then
    seen="$RUNNER_TEMP/skirl-cleanup-volumes"
    if ! $check; then
      rm -f "$seen"
      docker volume ls -q >"$seen.new" 2>/dev/null && mv "$seen.new" "$seen"
    elif [ -f "$seen" ]; then
      new=$(docker volume ls -q --filter dangling=true 2>/dev/null | grep -vxF -f "$seen")
      if [ -n "$new" ]; then
        echo "cleanup: removing $(printf '%s\n' "$new" | wc -l | tr -d ' ') unused volume(s) this job made"
        docker volume rm $new >/dev/null 2>&1
      fi
    fi
  fi
fi

$check || exit 0

# Nothing of Skirl's may be left listening: the ports its jobs use.
sleep 1
left=0
ports='80 443 8080 8099 18090 18091 18443 18480 18491 18520 18530 18531 18540 18550 18560 18570 18580 18581 18590 18600 18610 18611 18612'
listening=$(ss -ltnH 2>/dev/null | awk '{print $4}' | sed 's/.*://' | sort -un)
for p in $ports; do
  if printf '%s\n' "$listening" | grep -qx "$p"; then
    echo "::error::port $p is still listening after the job"
    left=1
  fi
done
if command -v docker >/dev/null 2>&1 && [ -n "$(docker ps -aq --filter 'name=^skirl' 2>/dev/null)" ]; then
  echo "::error::containers named skirl… are still there"
  left=1
fi
if pgrep -f -- 'skirl-e2e serve|skirl-posture serve' >/dev/null 2>&1; then
  echo "::error::a Skirl test server is still running"
  left=1
fi
[ "$left" = 0 ] && echo "cleanup: nothing of Skirl's left on this machine"
exit "$left"
