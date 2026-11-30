// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"bytes"
	"compress/gzip"
	"net/http"
	"strconv"
	"strings"
)

// API compression (docs/specs/T1a.md, section 1). Compressing a response
// that holds a secret next to text an attacker chooses lets someone who
// sees the encrypted traffic learn the secret from the sizes (BREACH). So
// only the routes registered with gzipJSON are compressed, and only those
// whose answers hold neither: lists of topics, people, devices and
// templates, and the admin figures. Everything else is sent as it is:
// above all every response with message text in it (a message can carry a
// code or a password, and anyone who may publish to a topic the reader
// follows writes the messages beside it, and makes the app fetch the list
// again by publishing), tokens, the setup token check, sign-in, keys,
// streams, files and the whole ntfy-compatible API.

// gzipMin: smaller answers are sent as they are; they would hardly shrink.
const gzipMin = 1024

// acceptsGzip reports whether an Accept-Encoding header allows gzip.
func acceptsGzip(header string) bool {
	ok := false
	for part := range strings.SplitSeq(header, ",") {
		name, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		name = strings.ToLower(strings.TrimSpace(name))
		if name != "gzip" && name != "x-gzip" && name != "*" {
			continue
		}
		q := 1.0
		if k, v, found := strings.Cut(strings.TrimSpace(params), "="); found && strings.EqualFold(strings.TrimSpace(k), "q") {
			f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
			if err != nil || f < 0 || f > 1 {
				f = 0
			}
			q = f
		}
		if name == "*" {
			if !ok {
				ok = q > 0
			}
			continue
		}
		return q > 0 // gzip named: its own weight decides
	}
	return ok
}

// bufferedResponse holds an answer until the handler returns.
type bufferedResponse struct {
	http.ResponseWriter
	status int
	body   bytes.Buffer
}

func (b *bufferedResponse) WriteHeader(code int) {
	if b.status == 0 {
		b.status = code
	}
}

func (b *bufferedResponse) Write(p []byte) (int, error) {
	if b.status == 0 {
		b.status = http.StatusOK
	}
	return b.body.Write(p)
}

// gzipJSON compresses a route's answer with gzip when the client accepts
// it and the answer is a success of at least gzipMin bytes. Only for
// routes whose answers carry no secret and no message text (see above),
// none of them a stream.
func gzipJSON(fn nativeFunc) nativeFunc {
	return func(w http.ResponseWriter, r *http.Request, c caller) {
		w.Header().Add("Vary", "Accept-Encoding")
		if !acceptsGzip(r.Header.Get("Accept-Encoding")) {
			fn(w, r, c)
			return
		}
		b := &bufferedResponse{ResponseWriter: w}
		fn(b, r, c)
		if b.status == 0 {
			b.status = http.StatusOK
		}
		body := b.body.Bytes()
		hdr := w.Header()
		if b.status == http.StatusOK && len(body) >= gzipMin && hdr.Get("Content-Encoding") == "" && r.Method != http.MethodHead {
			var z bytes.Buffer
			zw, _ := gzip.NewWriterLevel(&z, gzip.DefaultCompression) // a valid level: no error
			_, _ = zw.Write(body)                                     // a bytes.Buffer does not fail
			_ = zw.Close()
			body = z.Bytes()
			hdr.Set("Content-Encoding", "gzip")
		}
		hdr.Set("Content-Length", strconv.Itoa(len(body)))
		w.WriteHeader(b.status)
		_, _ = w.Write(body)
	}
}
