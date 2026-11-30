#!/bin/sh
# SPDX-License-Identifier: AGPL-3.0-only
#
# Prints NAME=IMAGE for every "FROM IMAGE AS NAME" line of a Dockerfile, for
# a workflow step's $GITHUB_OUTPUT, and fails, printing nothing, when one is
# not pinned as tag@sha256:digest: a step that fell back to a tag that moves
# (buildx's default BuildKit, for one) would build the release unnoticed
# (SEC1 CI4).
#
#   scripts/ci/pinned-images.sh .github/tools/Dockerfile >> "$GITHUB_OUTPUT"
set -eu

[ $# -eq 1 ] || { echo "usage: $0 DOCKERFILE" >&2; exit 2; }
out=$(awk '
  $1 == "FROM" {
    n = NF; image = $(n - 2)
    if ($(n - 1) != "AS" || image !~ /^[a-z0-9][a-z0-9._\/-]*:[A-Za-z0-9_][A-Za-z0-9._-]*@sha256:[0-9a-f]{64}$/) {
      printf "%s:%d: want FROM image:tag@sha256:digest AS name, not: %s\n", FILENAME, NR, $0 > "/dev/stderr"
      bad = 1
    }
    print $n "=" image
  }
  END { exit bad }' "$1")
[ -n "$out" ] || { echo "$1 has no FROM line" >&2; exit 1; }
printf '%s\n' "$out"
