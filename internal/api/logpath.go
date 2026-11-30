// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"net/http"
	"path"
	"strings"

	"github.com/homelabza/skirl/internal/attach"
)

// receiptPrefix is where the service worker posts receipt tokens.
const receiptPrefix = "/api/v1/receipts/"

// appFilePrefix is where the app fetches a file with its session
// (nativeFilePath): the same id as /file/<id>.
const appFilePrefix = "/api/v1/files/"

// LogPath is a request's path as the server's log shows it, without the
// secrets an address can hold (docs/specs/T3.md, item 2): a file's link
// keeps the first 6 characters of its id (attach.LogID), since the id is
// all a download needs, on /file/ and on the app's /api/v1/files/ alike; a
// receipt token is left out (a report of a failed step, <token>/failure,
// keeps its /failure). The query string, where ntfy's ?auth= carries
// credentials, is never logged at all; nor are headers or bodies.
func LogPath(p string) string {
	clean := path.Clean("/" + p) // as the router reads it, so //file/<id> is caught too
	switch {
	case strings.HasPrefix(clean, receiptPrefix) && strings.HasSuffix(clean, "/failure") && strings.Count(clean, "/") == 5:
		return receiptPrefix + "…/failure"
	case strings.HasPrefix(clean, receiptPrefix):
		return receiptPrefix + "…"
	case strings.HasPrefix(clean, "/file/"):
		return "/file/" + attach.LogID(strings.TrimPrefix(clean, "/file/"))
	case strings.HasPrefix(clean, appFilePrefix):
		return appFilePrefix + attach.LogID(strings.TrimPrefix(clean, appFilePrefix))
	}
	return p
}

// logPath is LogPath for r.
func logPath(r *http.Request) string { return LogPath(r.URL.Path) }
