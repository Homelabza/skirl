// SPDX-License-Identifier: AGPL-3.0-only

// Package compat holds black-box tests of the ntfy-compatible HTTP API,
// written from docs.ntfy.sh/publish/, docs.ntfy.sh/subscribe/api/ and
// docs.ntfy.sh/config/#access-control.
//
// By default the suite starts Skirl in-process on a random port, with the
// users, tokens and topics of the auth tests already in place (see
// fixtures). Every request carries the admin token unless a test says
// otherwise, because Skirl is private by default.
//
//	SKIRL_COMPAT_URL=http://host:port   run against that server instead
//	SKIRL_COMPAT_TARGET=ntfy            it is ntfy: skip tests tagged skirl-differs
//	SKIRL_COMPAT_SLOW=1                 also run the 45-second keepalive test
//	SKIRL_COMPAT_AUTH_LIMIT=1           also run TestAuthFailureLimit against
//	                                    SKIRL_COMPAT_URL (it locks the address out)
//
// Against SKIRL_COMPAT_URL the auth tests need these, and skip without them:
//
//	SKIRL_COMPAT_ADMIN_USER, SKIRL_COMPAT_ADMIN_PASSWORD, SKIRL_COMPAT_ADMIN_TOKEN
//	SKIRL_COMPAT_MEMBER_USER, SKIRL_COMPAT_MEMBER_PASSWORD, SKIRL_COMPAT_MEMBER_TOKEN
//	SKIRL_COMPAT_EXPIRED_TOKEN, SKIRL_COMPAT_REVOKED_TOKEN
//	SKIRL_COMPAT_SCOPED_TOKEN (Skirl only: publish-only, scoped to auth-private)
//
// The golden check (make compat-golden) runs the suite against
// binwiederhier/ntfy twice: the M1 tests against an open server, the auth
// tests against one with auth-file and auth-default-access: deny-all
// (fixtures made with ntfy's own CLI, test/compat/ntfy-auth-fixtures.sh).
// Every test must pass on both servers, except those tagged skirl-differs,
// whose comment names the intended difference (listed in
// docs/ntfy-compat.md).
package compat

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

var (
	baseURL   string
	onNtfy    bool
	inProcess bool
	client    = &http.Client{Timeout: 30 * time.Second}
	// fx are the auth fixtures; fx.adminToken goes with every request.
	fx fixtures
)

func TestMain(m *testing.M) {
	onNtfy = os.Getenv("SKIRL_COMPAT_TARGET") == "ntfy"
	if u := os.Getenv("SKIRL_COMPAT_URL"); u != "" {
		baseURL = strings.TrimRight(u, "/")
		fx = fixturesFromEnv()
		os.Exit(m.Run())
	}
	inProcess = true
	os.Exit(runInProcess(m))
}

// runInProcess starts Skirl on 127.0.0.1:0 with a throwaway data dir and
// the auth fixtures, rate limits off (the replay test alone publishes
// thousands of messages).
func runInProcess(m *testing.M) int {
	dir, err := os.MkdirTemp("", "skirl-compat-*")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer os.RemoveAll(dir)
	// The golden ntfy runs in UTC; templates' date functions use the
	// server's zone, so the in-process Skirl does too.
	time.Local = time.UTC
	if fx, err = provision(dir, true); err != nil {
		fmt.Fprintln(os.Stderr, "fixtures:", err)
		return 1
	}
	url, stop, err := startSkirl(dir, true)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	baseURL = url
	code := m.Run()
	if err := stop(); err != nil {
		fmt.Fprintln(os.Stderr, "serve:", err)
		code = 1
	}
	return code
}

// skirlDiffers marks a test that describes intended Skirl behaviour ntfy
// does not share. reason names the difference; the golden run skips it.
func skirlDiffers(t *testing.T, reason string) {
	t.Helper()
	if onNtfy {
		t.Skip("skirl-differs: " + reason)
	}
}

// topic returns a fresh topic name, so tests never see each other's messages
// on a shared server.
func topic(t *testing.T) string {
	t.Helper()
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return fmt.Sprintf("compat_%x", b)
}

type response struct {
	status      int
	contentType string
	header      http.Header
	body        string
}

func (r response) json(t *testing.T) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(r.body), &m); err != nil {
		t.Fatalf("not a JSON object (status %d): %q", r.status, r.body)
	}
	return m
}

// lines decodes a newline-delimited JSON body.
func (r response) lines(t *testing.T) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(r.body), "\n") {
		if l == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("line %q: %v", l, err)
		}
		out = append(out, m)
	}
	return out
}

// authorize sends the admin token, unless the header map has its own
// Authorization entry ("" means none at all).
func authorize(req *http.Request, header map[string]string) {
	if v, ok := header["Authorization"]; ok {
		if v == "" {
			req.Header.Del("Authorization")
		}
		return
	}
	if fx.adminToken != "" {
		req.Header.Set("Authorization", "Bearer "+fx.adminToken)
	}
}

// authHeader is header as an http.Header, with the admin token added as
// authorize does (for WebSocket dials).
func authHeader(header map[string]string) http.Header {
	req, _ := http.NewRequest(http.MethodGet, "/", nil)
	for k, v := range header {
		req.Header.Set(k, v)
	}
	authorize(req, header)
	return req.Header
}

func do(t *testing.T, method, path, body string, header map[string]string) response {
	t.Helper()
	return doAt(t, baseURL, method, path, body, header)
}

func doAt(t *testing.T, base, method, path, body string, header map[string]string) response {
	t.Helper()
	req, err := http.NewRequest(method, base+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	authorize(req, header)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return response{status: resp.StatusCode, contentType: resp.Header.Get("Content-Type"), header: resp.Header, body: string(b)}
}

// publish POSTs body to /topic and requires success.
func publish(t *testing.T, topic, body string, header map[string]string) map[string]any {
	t.Helper()
	r := do(t, http.MethodPost, "/"+topic, body, header)
	if r.status != http.StatusOK {
		t.Fatalf("publish to %s: %d %s", topic, r.status, r.body)
	}
	return r.json(t)
}

// poll fetches /topics/json with the query and returns the messages.
func poll(t *testing.T, topics, query string) []map[string]any {
	t.Helper()
	r := do(t, http.MethodGet, "/"+topics+"/json?"+query, "", nil)
	if r.status != http.StatusOK {
		t.Fatalf("poll %s?%s: %d %s", topics, query, r.status, r.body)
	}
	return r.lines(t)
}

func messages(ms []map[string]any) string {
	out := make([]string, len(ms))
	for i, m := range ms {
		out[i], _ = m["message"].(string)
	}
	return strings.Join(out, ",")
}

// wantError checks ntfy's error shape: {"code":..,"http":..,"error":".."}.
func wantError(t *testing.T, r response, status, code int) {
	t.Helper()
	if r.status != status {
		t.Fatalf("status %d, want %d: %s", r.status, status, r.body)
	}
	m := r.json(t)
	if m["code"] != float64(code) || m["http"] != float64(status) {
		t.Fatalf("error %v, want code %d", m, code)
	}
	if s, _ := m["error"].(string); s == "" {
		t.Fatalf("error text missing: %v", m)
	}
}

// liveStream is an open subscription.
type liveStream struct {
	t      *testing.T
	resp   *http.Response
	lines  chan string
	cancel context.CancelFunc
}

func subscribe(t *testing.T, path string) *liveStream {
	t.Helper()
	return subscribeWith(t, path, nil)
}

func subscribeWith(t *testing.T, path string, header map[string]string) *liveStream {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+path, nil)
	for k, v := range header {
		req.Header.Set(k, v)
	}
	authorize(req, header)
	// No client timeout: the stream stays open. The body is closed in t.Cleanup.
	resp, err := http.DefaultClient.Do(req) //nolint:bodyclose // closed in t.Cleanup below
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	s := &liveStream{t: t, resp: resp, lines: make(chan string, 64), cancel: cancel}
	go func() {
		defer close(s.lines)
		r := bufio.NewReader(resp.Body)
		for {
			l, err := r.ReadString('\n')
			if err != nil {
				return
			}
			s.lines <- l
		}
	}()
	t.Cleanup(func() { cancel(); resp.Body.Close() })
	return s
}

func (s *liveStream) next(timeout time.Duration) string {
	s.t.Helper()
	select {
	case l, ok := <-s.lines:
		if !ok {
			s.t.Fatal("stream closed")
		}
		return l
	case <-time.After(timeout):
		s.t.Fatalf("no line within %v", timeout)
		return ""
	}
}

func (s *liveStream) nextJSON() map[string]any {
	s.t.Helper()
	l := s.next(5 * time.Second)
	var m map[string]any
	if err := json.Unmarshal([]byte(l), &m); err != nil {
		s.t.Fatalf("line %q: %v", l, err)
	}
	return m
}
