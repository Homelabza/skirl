#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-only
#
# Creates the auth fixtures in a running ntfy container (auth-file set,
# auth-default-access deny-all) with ntfy's own CLI, and prints them as
# `export SKIRL_COMPAT_...=...` lines for the compat suite:
#
#   eval "$(test/compat/ntfy-auth-fixtures.sh <container>)"
#
# Passwords are random per run. Nothing secret goes to stderr.
set -euo pipefail

c=${1:?usage: ntfy-auth-fixtures.sh <container>}
admin_pw=$(openssl rand -hex 12)
member_pw=$(openssl rand -hex 12)

# quiet <what> <command...>: run it silently; on failure name only <what>,
# never the command line, which may carry a password.
quiet() { local what=$1; shift; "$@" >/dev/null 2>&1 || { echo "ntfy-auth-fixtures: $what failed" >&2; exit 1; }; }
token() { docker exec "$c" ntfy token add "$@" 2>&1 | grep -o 'tk_[A-Za-z0-9]*' | head -n1; }

quiet "user add compat-admin" docker exec -e NTFY_PASSWORD="$admin_pw" "$c" ntfy user add --role=admin compat-admin
quiet "user add compat-member" docker exec -e NTFY_PASSWORD="$member_pw" "$c" ntfy user add compat-member

admin_tok=$(token --label=admin compat-admin)
member_tok=$(token --label=member compat-member)
expired_tok=$(token --expires=1s --label=expired compat-member)
revoked_tok=$(token --label=revoked compat-member)
quiet "token remove" docker exec "$c" ntfy token remove compat-member "$revoked_tok"

# The same access as test/compat/fixtures_test.go gives Skirl's topics.
quiet "access compat-member auth-member-rw" docker exec "$c" ntfy access compat-member auth-member-rw read-write
quiet "access compat-member auth-member-ro" docker exec "$c" ntfy access compat-member auth-member-ro read-only
quiet "access compat-member auth-member-wo" docker exec "$c" ntfy access compat-member auth-member-wo write-only
quiet "access everyone auth-public-read" docker exec "$c" ntfy access everyone auth-public-read read-only
quiet "access everyone auth-public-write" docker exec "$c" ntfy access everyone auth-public-write write-only
quiet "access everyone auth-public" docker exec "$c" ntfy access everyone auth-public read-write

for v in "$admin_tok" "$member_tok" "$expired_tok" "$revoked_tok"; do
  [ ${#v} -eq 32 ] || { echo "ntfy token add did not print a token" >&2; exit 1; }
done

cat <<EOF
export SKIRL_COMPAT_ADMIN_USER=compat-admin
export SKIRL_COMPAT_ADMIN_PASSWORD=$admin_pw
export SKIRL_COMPAT_ADMIN_TOKEN=$admin_tok
export SKIRL_COMPAT_MEMBER_USER=compat-member
export SKIRL_COMPAT_MEMBER_PASSWORD=$member_pw
export SKIRL_COMPAT_MEMBER_TOKEN=$member_tok
export SKIRL_COMPAT_EXPIRED_TOKEN=$expired_tok
export SKIRL_COMPAT_REVOKED_TOKEN=$revoked_tok
EOF
