// SPDX-License-Identifier: AGPL-3.0-only

package webui

import (
	"net/http"
	"sync"

	"github.com/homelabza/skirl"
)

// The licences (RC1, 1.2): Skirl's own and the notices of everything it is
// built from, at fixed addresses, as plain text, linked from Help's footer
// (web/src/help/links.ts; web/tools/appLinks.test.ts reads the addresses
// here). The bytes are the repository's root files, embedded by the root
// package: the text the release archives and both images carry in
// /usr/share/doc/skirl/, never a copy of it (licences_test.go compares
// what is served with the files). They go out with the app's headers and
// policy, revalidated like the app's other files, and are no part of the
// web app's build, so no visit loads them until they are opened.
var licenceFiles = map[string]string{
	"licences/LICENSE":                skirl.Licence,
	"licences/THIRD_PARTY_NOTICES.md": skirl.Notices,
}

// plainText is the licences' content type: every browser shows it as text
// and renders nothing in it (nosniff, securityHeaders).
const plainText = "text/plain; charset=utf-8"

// licenceAssets are licenceFiles ready to serve, each with its gzip copy,
// made once for every handler (they never change while the program runs).
var licenceAssets = sync.OnceValue(func() map[string]*asset {
	out := make(map[string]*asset, len(licenceFiles))
	for name, text := range licenceFiles {
		a := newAsset(name, []byte(text))
		a.contentType = plainText
		a.addVariant(encGzip, gzipped(a.data))
		out[name] = a
	}
	return out
})

// serveLicence answers a request for one of the licences, if it is one:
// the dev proxy's way to the same files (with --dev-web, the rest of the
// app comes from Vite).
func serveLicence(w http.ResponseWriter, r *http.Request) bool {
	a, ok := licenceAssets()[assetName(r.URL.Path)]
	if !ok || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		return false
	}
	securityHeaders(w.Header(), ContentSecurityPolicy)
	serveAsset(w, r, a)
	return true
}
