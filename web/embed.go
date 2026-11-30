// SPDX-License-Identifier: AGPL-3.0-only

// Package web holds the built web app so the server binary can embed it.
//
// The go:embed directive has to live here, next to dist/, because embed patterns
// cannot reach parent directories. Serving logic lives in internal/webui.
//
// dist/ is produced by `npm run build` (or `make web`) and is not committed, so
// this package does not compile until the web app has been built once.
package web

import (
	"embed"
	"io/fs"
)

// all: keeps files whose names start with "." or "_" (Rollup can emit "_" chunks).
//
//go:embed all:dist
var dist embed.FS

// Dist returns the built web app with dist/ as its root.
func Dist() (fs.FS, error) {
	return fs.Sub(dist, "dist")
}
