// SPDX-License-Identifier: AGPL-3.0-only

// Package webui serves the single-page web app: from the files embedded in the
// binary, or, during development, by proxying to the Vite dev server.
package webui

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"
)

const (
	// Vite writes content-hashed files under this directory (build.assetsDir in
	// web/vite.config.ts), so they can be cached forever.
	hashedDir = "assets/"

	// ContentSecurityPolicy is sent with every web app response. No inline
	// scripts (the theme is set by /theme.js), no inline <style> elements,
	// no remote anything; style attributes are allowed because the UI
	// library positions its popups with them. script-src and object-src are
	// named rather than left to default-src (SEC1 XSS4): scripts only from
	// Skirl's own origin, where every other answer forbids sniffing (so a
	// sender's text is never one, api.Headers), and no plugins at all.
	ContentSecurityPolicy = "default-src 'self'; script-src 'self'; object-src 'none'; img-src 'self' data:; style-src 'self'; style-src-attr 'unsafe-inline'; " +
		"connect-src 'self'; worker-src 'self'; manifest-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"

	// ExternalImagesPolicy is ContentSecurityPolicy with img-src https:,
	// sent while "Load pictures from other sites" is on (docs/specs/M6b.md,
	// section 8): readers' browsers then load publisher icons and pictures
	// from wherever a publisher names, over HTTPS only. Never http:.
	ExternalImagesPolicy = "default-src 'self'; script-src 'self'; object-src 'none'; img-src 'self' data: https:; style-src 'self'; style-src-attr 'unsafe-inline'; " +
		"connect-src 'self'; worker-src 'self'; manifest-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"

	// WorkerContentSecurityPolicy is the service worker's (/sw.js): the
	// page's, except that it may connect anywhere. A worker is governed by
	// the policy its own script is served with, so this is how a reader's
	// browser runs a message's http action (docs/specs/M6b.md, section 5)
	// while the page itself stays at connect-src 'self'. The worker runs
	// only actions of messages it reads from this server, never a request
	// a page hands it.
	WorkerContentSecurityPolicy = "default-src 'self'; script-src 'self'; object-src 'none'; img-src 'self' data:; style-src 'self'; " +
		"connect-src 'self' https: http:; worker-src 'self'; manifest-src 'self'; base-uri 'none'; form-action 'self'"

	// PermissionsPolicy switches off, for the app and anything it could
	// ever frame, every powerful feature it does not use (SEC1 XSS6). It
	// uses only the clipboard (copy buttons) and notifications, which no
	// permissions policy governs. Reading the clipboard is left to the
	// browser's own permission prompt (the copy tests read back what was
	// copied). Only names Chromium knows: it reports an unknown one on the
	// console. So not browsing-topics: Chromium removed the Topics API
	// (blink-dev, "Intent to Deprecate and Remove: Topics API"), and
	// Chromium 159 reports the name as unrecognised on every page; Skirl's
	// pages run only their own scripts, which never ask for topics.
	// Firefox and Safari do not read the header; what it switches off is
	// not used there either. Sent with the app's pages only (a policy
	// applies to documents), not with every script and picture.
	PermissionsPolicy = "accelerometer=(), autoplay=(), camera=(), clipboard-write=(self), display-capture=(), " +
		"encrypted-media=(), fullscreen=(), geolocation=(), gyroscope=(), hid=(), idle-detection=(), magnetometer=(), microphone=(), " +
		"midi=(), payment=(), picture-in-picture=(), publickey-credentials-get=(), screen-wake-lock=(), serial=(), usb=(), " +
		"web-share=(), xr-spatial-tracking=()"

	workerScript = "sw.js"

	cacheImmutable = "public, max-age=31536000, immutable"
	// Everything else, index.html, /sw.js and /manifest.webmanifest
	// included, must be revalidated on every use (a service worker must
	// never be cached for long: it is how new versions arrive). The ETag
	// makes that a cheap 304.
	cacheRevalidate = "no-cache"
)

// Content types for the files Vite emits. A fixed table rather than the mime
// package, whose answers depend on the host's /etc/mime.types.
var contentTypes = map[string]string{
	".html":        "text/html; charset=utf-8",
	".js":          "text/javascript; charset=utf-8",
	".mjs":         "text/javascript; charset=utf-8",
	".css":         "text/css; charset=utf-8",
	".json":        "application/json",
	".map":         "application/json",
	".webmanifest": "application/manifest+json",
	".svg":         "image/svg+xml",
	".png":         "image/png",
	".jpg":         "image/jpeg",
	".jpeg":        "image/jpeg",
	".gif":         "image/gif",
	".webp":        "image/webp",
	".avif":        "image/avif",
	".ico":         "image/x-icon",
	".woff2":       "font/woff2",
	".woff":        "font/woff",
	".txt":         "text/plain; charset=utf-8",
	".wasm":        "application/wasm",
	".xml":         "application/xml",
}

type asset struct {
	data         []byte
	etag         string
	contentType  string
	cacheControl string
	// variants are the compressed copies, by Content-Encoding.
	variants map[string]variant
}

type handler struct {
	assets map[string]*asset
	index  *asset
	// externalImages reads the setting at each request (nil: off).
	externalImages func() bool
}

// New returns a handler serving the web app in fsys, which must have
// index.html at its root. externalImages (nil: never) says whether the
// page's policy lets images load from other sites now.
//
// Paths that match a file are served as that file. Paths without a file
// extension outside assets/ get index.html, so client-side routes and deep
// links work. Anything else is 404.
func New(fsys fs.FS, externalImages func() bool) (http.Handler, error) {
	h := &handler{assets: make(map[string]*asset), externalImages: externalImages}
	// The build's compressed copies (name.br, name.gz) are not files of
	// their own: they are kept for the file they copy.
	copies := map[string]map[string][]byte{}
	err := fs.WalkDir(fsys, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.Type().IsRegular() {
			return nil
		}
		data, err := fs.ReadFile(fsys, name)
		if err != nil {
			return err
		}
		for enc, suffix := range siblings {
			if base, ok := strings.CutSuffix(name, suffix); ok {
				if copies[base] == nil {
					copies[base] = map[string][]byte{}
				}
				copies[base][enc] = data
				return nil
			}
		}
		h.assets[name] = newAsset(name, data)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("webui: read web app files: %w", err)
	}
	for name, a := range h.assets {
		if !compressible(a.contentType) {
			continue
		}
		have := copies[name]
		a.addVariant(encBrotli, have[encBrotli])
		gz := have[encGzip]
		if gz == nil {
			gz = gzipped(a.data)
		}
		a.addVariant(encGzip, gz)
	}
	index, ok := h.assets["index.html"]
	if !ok {
		return nil, errors.New("webui: index.html missing from the web app; build it first (make web)")
	}
	h.index = index
	// The licences are the server's own, never a file of the build.
	for name, a := range licenceAssets() {
		if _, ok := h.assets[name]; ok {
			return nil, fmt.Errorf("webui: the web app has a file at %s, where the server serves its licence (licences.go)", name)
		}
		h.assets[name] = a
	}
	return h, nil
}

func newAsset(name string, data []byte) *asset {
	sum := sha256.Sum256(data)
	ct, ok := contentTypes[strings.ToLower(path.Ext(name))]
	if !ok {
		ct = http.DetectContentType(data)
	}
	cc := cacheRevalidate
	if strings.HasPrefix(name, hashedDir) {
		cc = cacheImmutable
	}
	return &asset{
		data:         data,
		etag:         `"` + hex.EncodeToString(sum[:16]) + `"`,
		contentType:  ct,
		cacheControl: cc,
	}
}

// securityHeaders are set on every response of the embedded web app (not
// on the API, and not in --dev-web mode, where Vite's dev server needs
// inline scripts).
//
// Cross-Origin-Resource-Policy: same-origin, so no other site can load the
// app's pages, scripts or pictures into its own (SEC1 XSS6); the pages
// get the Permissions-Policy above. Cross-Origin-Opener-Policy is the server's
// (api.Headers): it is sent only where browsers apply it.
// Cross-Origin-Embedder-Policy is not sent: it would stop the pictures
// from other sites a reader may turn on (none send CORP, and Safari has no
// credentialless mode), and the app uses nothing that needs cross-origin
// isolation (SharedArrayBuffer, precise timers).
func securityHeaders(h http.Header, policy string) {
	h.Set("Content-Security-Policy", policy)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	policy := ContentSecurityPolicy
	if h.externalImages != nil && h.externalImages() {
		policy = ExternalImagesPolicy
	}
	securityHeaders(w.Header(), policy)
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	name := assetName(r.URL.Path)
	a, ok := h.assets[name]
	if !ok {
		if strings.HasPrefix(name, hashedDir) || path.Ext(name) != "" {
			http.NotFound(w, r)
			return
		}
		a = h.index
	}

	hdr := w.Header()
	if name == workerScript {
		hdr.Set("Content-Security-Policy", WorkerContentSecurityPolicy)
	}
	if a == h.index {
		// A page of the app: the only kind of answer a policy applies to.
		hdr.Set("Permissions-Policy", PermissionsPolicy)
	}
	serveAsset(w, r, a)
}

// assetName is a request path as a name in the asset map. It is cleaned
// against a rooted path so ".." can never climb out; lookups are map-only,
// so nothing outside the embedded files is reachable anyway.
func assetName(p string) string {
	return strings.TrimPrefix(path.Clean("/"+p), "/")
}

// serveAsset answers with a, compressed when the client takes it; the
// security headers are the caller's.
func serveAsset(w http.ResponseWriter, r *http.Request, a *asset) {
	hdr := w.Header()
	hdr.Set("Content-Type", a.contentType)
	hdr.Set("Cache-Control", a.cacheControl)
	data, etag := a.data, a.etag
	if len(a.variants) > 0 {
		// Every answer for this path depends on Accept-Encoding, the
		// uncompressed one included, so a cache keeps them apart.
		hdr.Add("Vary", "Accept-Encoding")
		if enc := negotiate(r.Header.Get("Accept-Encoding"), a.variants); enc != "" {
			v := a.variants[enc]
			data, etag = v.data, v.etag
			hdr.Set("Content-Encoding", enc)
			// ServeContent leaves Content-Length out once an encoding is
			// set (it guards against compressing wrappers); these bytes
			// are the whole answer. A range or an error sets its own.
			hdr.Set("Content-Length", strconv.Itoa(len(data)))
		}
	}
	hdr.Set("ETag", etag)
	// ServeContent answers HEAD, If-None-Match and Range from these bytes
	// (a range is of the encoded copy, as RFC 9110 has it).
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
}
