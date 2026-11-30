// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"errors"
	"io"
	"net/http"
	"os"
	"time"
)

// Request bodies have a deadline (SEC2, INPUT4). The HTTP server bounds
// the headers (ReadHeaderTimeout) but cannot bound bodies with one fixed
// time: a file may be 15 MB on a slow link, and the streams (the ntfy
// subscriptions, /api/v1/events, the setup probes) last for hours, which
// a server-wide ReadTimeout would have to allow (or, for WebSockets after
// the hijack, cut). So each body gets a deadline that moves with what has
// arrived: BodyGrace for the first bytes, then one second more for every
// BodyMinRate bytes, as Apache's mod_reqtimeout does with
// "body=20,MinRate=500" (https://httpd.apache.org/docs/2.4/mod/mod_reqtimeout.html).
// A body that stalls or trickles is cut at its deadline, so the most one
// request can hold a connection is BodyGrace plus its size limit at the
// minimum rate; a body that keeps up finishes however long it takes. A
// request without a body (every stream) is not touched, and once a body
// has been read to its end the server clears the deadline itself.
const (
	BodyGrace   = 30 * time.Second
	BodyMinRate = 2 << 10 // bytes a second: 16 kbit/s, slower than any mobile link still in use
)

var (
	// ErrBodyTooSlow is what reading a request body returns once it is
	// past its deadline. The API answers it with 40086.
	ErrBodyTooSlow = errors.New("the request body arrived too slowly")
	// ErrBodyIncomplete is what reading a request body returns when the
	// client stopped before the length it announced (it closed the
	// connection). The API answers it with 40087, and publishes nothing.
	ErrBodyIncomplete = errors.New("the request body ended before its length")
)

// BodyDeadline gives every request body that deadline. w must be the
// server's own ResponseWriter (or one that unwraps to it), whose
// connection the deadline is set on.
func BodyDeadline(next http.Handler, grace time.Duration, rate int64) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body != nil && r.Body != http.NoBody {
			r.Body = &deadlineBody{body: r.Body, rc: http.NewResponseController(w), start: time.Now(), grace: grace, rate: rate}
		}
		next.ServeHTTP(w, r)
	})
}

type deadlineBody struct {
	body  io.ReadCloser
	rc    *http.ResponseController
	start time.Time
	grace time.Duration
	rate  int64
	n     int64
	err   error
}

func (b *deadlineBody) Read(p []byte) (int, error) {
	if b.err != nil {
		return 0, b.err
	}
	due := b.start.Add(b.grace + time.Duration(b.n)*time.Second/time.Duration(b.rate))
	// ErrNotSupported (a writer that cannot set deadlines: tests'
	// recorders) leaves the body as it was.
	_ = b.rc.SetReadDeadline(due)
	n, err := b.body.Read(p)
	b.n += int64(n)
	switch {
	case err == nil, errors.Is(err, io.EOF):
	case errors.Is(err, os.ErrDeadlineExceeded):
		b.err = ErrBodyTooSlow
		return n, b.err
	case errors.Is(err, io.ErrUnexpectedEOF):
		b.err = ErrBodyIncomplete
		return n, b.err
	}
	return n, err
}

func (b *deadlineBody) Close() error { return b.body.Close() }

// bodyCut is the API's answer to a body that was cut or ended early, or
// nil for any other error.
func bodyCut(err error) *apiError {
	switch {
	case errors.Is(err, ErrBodyTooSlow):
		return errBodyTooSlow
	case errors.Is(err, ErrBodyIncomplete):
		return errBodyIncomplete
	}
	return nil
}
