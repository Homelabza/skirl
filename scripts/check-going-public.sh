#!/bin/sh
# SPDX-License-Identifier: AGPL-3.0-only
#
# Checks, read-only, the GitHub settings that must be true of the repository
# before it is made public and after (docs/security/going-public.md): one
# line per check, pass, FAIL or "cannot check" with what the signed-in
# account lacks. It only reads: `gh api` GET requests, two anonymous GET
# requests to ghcr.io per image (a pull token and the manifest of the
# version in VERSION, as anyone pulling the image makes), `git grep` and
# `git log`; it never changes a setting. Needs gh signed in as an owner of
# the organisation, and Go. Run it in a clone of the repository, the one to
# be published or the published one: the tree checks read that clone's
# files and history.
#
#   scripts/check-going-public.sh [owner/repo]     default homelabza/skirl
#
# Exit status: 0 when every check passes, 1 when one fails, 2 when none
# fails but one could not be checked. GH names another gh and GHCR another
# registry (tests use them).
cd "$(dirname "$0")/.." || exit 2
exec go run ./scripts/goingpublic "$@"
