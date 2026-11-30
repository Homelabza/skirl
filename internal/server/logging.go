// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"bufio"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/homelabza/skirl/internal/api"
)

// logRequests logs one line per request after it completes.
func logRequests(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w}
		next.ServeHTTP(rec, r)

		status := rec.status
		if status == 0 {
			// Nothing written: net/http sends 200.
			status = http.StatusOK
		}
		// The path only, never the query (from M2 on, ?auth= carries
		// credentials), and without the secrets a path can hold: a file's
		// id, a receipt token (api.LogPath).
		log.LogAttrs(r.Context(), slog.LevelInfo, "request",
			slog.String("method", r.Method),
			slog.String("path", api.LogPath(r.URL.Path)),
			slog.Int("status", status),
			slog.Int64("bytes", rec.bytes),
			slog.Duration("duration", time.Since(start)),
			slog.String("remote", r.RemoteAddr),
		)
	})
}

// statusRecorder captures the status code and body size. Unwrap lets
// http.ResponseController reach the underlying writer's Flush and Hijack,
// which streaming responses and WebSocket upgrades need.
type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int64
}

func (r *statusRecorder) WriteHeader(code int) {
	if r.status == 0 {
		r.status = code
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	n, err := r.ResponseWriter.Write(b)
	r.bytes += int64(n)
	return n, err
}

func (r *statusRecorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}

// Hijack records a connection upgrade. httputil.ReverseProxy (the dev proxy's
// WebSocket) writes its 101 straight to the hijacked connection, so without
// this the log would show 200.
func (r *statusRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, brw, err := http.NewResponseController(r.ResponseWriter).Hijack()
	if err == nil && r.status == 0 {
		r.status = http.StatusSwitchingProtocols
	}
	return conn, brw, err
}
