// SPDX-License-Identifier: AGPL-3.0-only

// Package skirl holds the two files of the repository's root that the
// server carries as they are (RC1, 1.2): Skirl's licence and the notices of
// everything the programs are built from. The release archives and both
// images ship the same two files (/usr/share/doc/skirl/), and the server
// serves these bytes at /licences/ (internal/webui), so the files at the
// root are the one copy of each.
//
// The go:embed directives have to live here, next to the files, because
// embed patterns cannot reach parent directories (as web/embed.go does for
// web/dist).
package skirl

import _ "embed"

// Licence is LICENSE: the GNU Affero General Public License, version 3.
//
//go:embed LICENSE
var Licence string

// Notices is THIRD_PARTY_NOTICES.md (scripts/release notices).
//
//go:embed THIRD_PARTY_NOTICES.md
var Notices string
