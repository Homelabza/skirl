// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func logLine(t *testing.T, buf *bytes.Buffer) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(buf.Bytes(), &m); err != nil {
		t.Fatalf("log output %q: %v", buf.String(), err)
	}
	return m
}

func TestLogRequests(t *testing.T) {
	tests := []struct {
		name    string
		handler http.HandlerFunc
		status  float64
		bytes   float64
	}{
		{"implicit 200", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "hello") }, 200, 5},
		{"explicit status", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusTeapot)
			_, _ = io.WriteString(w, "tea")
		}, 418, 3},
		{"nothing written", func(http.ResponseWriter, *http.Request) {}, 200, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			h := logRequests(slog.New(slog.NewJSONHandler(&buf, nil)), tt.handler)
			h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/mytopic", nil))

			m := logLine(t, &buf)
			if m["msg"] != "request" || m["method"] != "POST" || m["path"] != "/mytopic" {
				t.Errorf("unexpected log line %v", m)
			}
			if m["status"] != tt.status || m["bytes"] != tt.bytes {
				t.Errorf("status=%v bytes=%v, want %v %v", m["status"], m["bytes"], tt.status, tt.bytes)
			}
			if _, ok := m["duration"]; !ok {
				t.Error("no duration")
			}
		})
	}
}

func TestLogRequestsOmitsQuery(t *testing.T) {
	var buf bytes.Buffer
	h := logRequests(slog.New(slog.NewJSONHandler(&buf, nil)), http.NotFoundHandler())
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/t/json?auth=c2VjcmV0", nil))
	if strings.Contains(buf.String(), "auth") || strings.Contains(buf.String(), "c2VjcmV0") {
		t.Fatalf("query string leaked into the log: %s", buf.String())
	}
}

func TestLogRequestsRecordsHijackAs101(t *testing.T) {
	var buf bytes.Buffer
	h := logRequests(slog.New(slog.NewJSONHandler(&buf, nil)), http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		conn, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Errorf("hijack: %v", err)
			return
		}
		_, _ = io.WriteString(conn, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
		conn.Close()
	}))
	// The server forgets a hijacked connection, so ts.Close does not wait
	// for its handler: wait for logRequests itself to return instead.
	logged := make(chan struct{})
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(logged)
		h.ServeHTTP(w, r)
	}))
	defer ts.Close()

	resp, err := http.Get(ts.URL)
	if err == nil {
		resp.Body.Close()
	}
	select {
	case <-logged:
	case <-time.After(5 * time.Second):
		t.Fatal("the request was never logged")
	}
	if m := logLine(t, &buf); m["status"] != float64(101) {
		t.Fatalf("status = %v, want 101", m["status"])
	}
}

func TestStatusRecorderKeepsFlusher(t *testing.T) {
	var flushed bool
	h := logRequests(slog.New(slog.DiscardHandler), http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "chunk")
		flushed = http.NewResponseController(w).Flush() == nil
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if !flushed || !rec.Flushed {
		t.Fatal("Flush did not reach the underlying ResponseWriter")
	}
}

func TestReceiptTokensStayOutOfTheLog(t *testing.T) {
	// The receipt itself, and the routes a device moving to a new push key
	// posts its token to (SEC3 DEV3).
	for _, target := range []string{
		"/api/v1/receipts/xwzKdrUS-nFx_n9bXpF6og",
		"/api/v1/receipts/xwzKdrUS-nFx_n9bXpF6og/key",
		"/api/v1/receipts/xwzKdrUS-nFx_n9bXpF6og/move",
	} {
		var buf bytes.Buffer
		log := slog.New(slog.NewTextHandler(&buf, nil))
		h := logRequests(log, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, target, nil))
		if strings.Contains(buf.String(), "xwzKdrUS") || !strings.Contains(buf.String(), "path=/api/v1/receipts/…") {
			t.Errorf("%s: log: %s", target, buf.String())
		}
	}
}

// A file's link needs no sign-in: the log keeps 6 characters of its id.
// The whole path, with secrets elsewhere: TestLogKeepsSecretsOut.
func TestRequestLogShortensFileLinks(t *testing.T) {
	const id = "eypcqmfyq3jj3vza6qm2xdvz4xiimtvh"
	for target, want := range map[string]string{
		"/file/" + id + ".png":   "path=/file/eypcqm…",
		"/file/" + id:            "path=/file/eypcqm…",
		"//file/" + id:           "path=/file/eypcqm…", // the router sends it on to /file/<id>
		"/file/" + id + "/clear": "path=/file/eypcqm…",
		// The app's own route to the same file (SEC3 AUTHZ7), with its session.
		"/api/v1/files/" + id + ".png": "path=/api/v1/files/eypcqm…",
		"/api/v1/files/" + id:          "path=/api/v1/files/eypcqm…",
		"//api/v1/files/" + id:         "path=/api/v1/files/eypcqm…",
		"/mytopic/json":                "path=/mytopic/json",
	} {
		var buf bytes.Buffer
		h := logRequests(slog.New(slog.NewTextHandler(&buf, nil)), http.NotFoundHandler())
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, target, nil))
		if strings.Contains(buf.String(), id[:7]) || !strings.Contains(buf.String(), want+" ") {
			t.Errorf("%s: %s", target, buf.String())
		}
	}
}
