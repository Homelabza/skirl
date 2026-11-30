// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"errors"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/homelabza/skirl/internal/attach"
	"github.com/homelabza/skirl/internal/ratelimit"
	"github.com/homelabza/skirl/internal/store"
)

// serveFile answers GET and HEAD /file/<id>[.<ext>]: an uploaded file, to
// anyone with the link (the link is the secret: 160 random bits) who may
// read its topic now (fileAccess): on a topic anyone may read, anyone with
// the link, as in ntfy.
//
// Files come back from Skirl's own address, so a file must never be able to
// act as a page of Skirl's (docs/specs/M6b.md, section 1): the type is the
// one detected from the content; only pictures, mp4, mp3 and PDF are served
// inline with it; everything else (HTML, SVG, XML, scripts, unknown) is an
// application/octet-stream download. Every answer forbids sniffing, runs
// anything that slips through in a sandbox with no rights, and may not be
// embedded by other sites. No cookie is read or set here (/api/v1/files,
// nativeFile, is the app's way in with its session).
func (h *Handler) serveFile(w http.ResponseWriter, r *http.Request) {
	hdr := w.Header()
	hdr.Set("X-Content-Type-Options", "nosniff")
	hdr.Set("Content-Security-Policy", "sandbox; default-src 'none'")
	hdr.Set("Cross-Origin-Resource-Policy", "same-site")
	hdr.Set("Access-Control-Allow-Origin", "*")
	hdr.Set("Referrer-Policy", "no-referrer")
	// A file is a message's: never kept in the browser's cache, where it
	// would outlast a sign-out (DEV2; SEC3 A1, with no Clear-Site-Data).
	// Refusals too (SEC3 AUTHZ7), so no answer of this route is kept.
	hdr.Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeError(w, h.log, r, errNotFound)
		return
	}
	id, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/file/"), ".")
	if h.attach == nil || !attach.ValidID(id) {
		writeError(w, h.log, r, errNotFound)
		return
	}
	f, fh, err := h.attach.Open(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, h.log, r, errNotFound)
		return
	}
	if err != nil {
		writeError(w, h.log, r, err)
		return
	}
	defer fh.Close()
	if !h.fileAccess(w, r, id, f) { // who may download it: file_access.go (SEC3 AUTHZ7)
		return
	}
	// The whole file or one range of it, counted as sent (file_range.go).
	modtime := time.Unix(f.CreatedAt, 0)
	n := planDownload(r, f.Size, modtime)
	if r.Method == http.MethodGet {
		visitor := attach.AddrKey(ratelimit.ClientAddr(r, h.proxy()))
		if err := h.attach.AllowDownload(visitor, n); err != nil {
			writeError(w, h.log, r, errBandwidthReached)
			return
		}
		cw := &countedBody{ResponseWriter: w, left: n}
		defer func() {
			if cw.trimmed {
				// Never the id: the link is the file's secret.
				h.log.Error("a file answer was cut at the bytes counted for it")
			}
		}()
		w = cw
	}
	disposition := "attachment"
	typ := "application/octet-stream"
	if attach.Inline(f.Type) {
		disposition, typ = "inline", f.Type
	}
	hdr.Set("Content-Type", typ)
	hdr.Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": f.Name}))
	http.ServeContent(w, r, "", modtime, fh)
}
