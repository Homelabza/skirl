// SPDX-License-Identifier: AGPL-3.0-only

package webui

import (
	"bytes"
	"compress/gzip"
	"strconv"
	"strings"
)

// Compressed copies of the text files (docs/specs/T1a.md, section 1). The
// web build writes name.br and name.gz beside each one (web/vite.config.ts,
// Node's zlib: brotli is not in Go's standard library), so nothing is
// compressed per request. A text file the build left without a .gz copy is
// gzipped once here, when the handler is made.

const (
	encBrotli = "br"
	encGzip   = "gzip"
)

// siblings are the compressed copies' suffixes, by encoding.
var siblings = map[string]string{encBrotli: ".br", encGzip: ".gz"}

// variant is one compressed copy of a file.
type variant struct {
	data []byte
	etag string
}

// compressible says whether a content type is worth compressing: text, and
// the text formats that are not text/*. Fonts and images are compressed
// already.
func compressible(contentType string) bool {
	ct, _, _ := strings.Cut(contentType, ";")
	switch ct {
	case "application/json", "application/manifest+json", "application/xml", "image/svg+xml", "application/wasm":
		return true
	}
	return strings.HasPrefix(ct, "text/")
}

// addVariant keeps a compressed copy when it is smaller than the file.
func (a *asset) addVariant(encoding string, data []byte) {
	if len(data) == 0 || len(data) >= len(a.data) {
		return
	}
	if a.variants == nil {
		a.variants = make(map[string]variant)
	}
	// A tag of its own per encoding: "<hash>-br", "<hash>-gz".
	tag := strings.TrimSuffix(a.etag, `"`) + "-" + siblings[encoding][1:] + `"`
	a.variants[encoding] = variant{data: data, etag: tag}
}

// gzipped returns data gzipped at the best compression.
func gzipped(data []byte) []byte {
	var b bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&b, gzip.BestCompression) // a valid level: no error
	_, _ = zw.Write(data)                                  // a bytes.Buffer does not fail
	_ = zw.Close()
	return b.Bytes()
}

// negotiate picks the encoding to send for an Accept-Encoding header, among
// those the file has: the one the client weights highest, brotli before
// gzip when the weights are equal, none when neither is acceptable.
// "identity" is always available, so a client refusing it is ignored.
func negotiate(header string, have map[string]variant) string {
	if len(have) == 0 || header == "" {
		return ""
	}
	q := map[string]float64{}
	star, starSet := 0.0, false
	for part := range strings.SplitSeq(header, ",") {
		name, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		name = strings.ToLower(strings.TrimSpace(name))
		w := 1.0
		for p := range strings.SplitSeq(params, ";") {
			k, v, ok := strings.Cut(strings.TrimSpace(p), "=")
			if ok && strings.EqualFold(strings.TrimSpace(k), "q") {
				if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil && f >= 0 && f <= 1 {
					w = f
				} else {
					w = 0
				}
			}
		}
		switch name {
		case "*":
			star, starSet = w, true
		case "x-gzip":
			name = encGzip
			fallthrough
		default:
			if old, ok := q[name]; !ok || w > old {
				q[name] = w
			}
		}
	}
	best, bestQ := "", 0.0
	for _, enc := range []string{encBrotli, encGzip} {
		if _, ok := have[enc]; !ok {
			continue
		}
		w, ok := q[enc]
		if !ok && starSet {
			w, ok = star, true
		}
		if ok && w > bestQ {
			best, bestQ = enc, w
		}
	}
	return best
}
