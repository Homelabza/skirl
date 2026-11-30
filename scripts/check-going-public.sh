#!/bin/sh
# SPDX-License-Identifier: AGPL-3.0-only
#
# Checks, read-only, the GitHub settings that must be true before the
# repository is made public (docs/security/going-public.md): one line per
# check, pass, FAIL or "cannot check" with what the signed-in account lacks.
# It only reads, with `gh api` GET requests, `git grep` and `git log`; it
# never changes a setting. Needs gh signed in as an owner of the
# organisation, and Go. Run it in a clone of the repository to be published:
# the tree checks read that clone's files and history.
#
#   scripts/check-going-public.sh [owner/repo]     default homelabza/skirl
#
# Exit status: 0 when every check passes, 1 when one fails, 2 when none
# fails but one could not be checked. GH names another gh (tests use it).
cd "$(dirname "$0")/.." || exit 2
exec go run ./scripts/goingpublic "$@"
