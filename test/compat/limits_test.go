// SPDX-License-Identifier: AGPL-3.0-only

package compat

import (
	"net/http"
	"os"
	"testing"
)

// limitTarget is a server with default limits for one test: in-process, a
// fresh Skirl; against SKIRL_COMPAT_URL, that server, and only when
// SKIRL_COMPAT_AUTH_LIMIT=1 says it may be locked out.
func limitTarget(t *testing.T) (string, fixtures) {
	t.Helper()
	if !inProcess {
		if os.Getenv("SKIRL_COMPAT_AUTH_LIMIT") != "1" {
			t.Skip("locks this address out; set SKIRL_COMPAT_AUTH_LIMIT=1 to run it")
		}
		needAuth(t)
		return baseURL, fx
	}
	dir := t.TempDir()
	f, err := provision(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	url, stop, err := startSkirl(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := stop(); err != nil {
			t.Error(err)
		}
	})
	return url, f
}

// Too many failed logins from one address: 429 42909, even for good
// credentials, with Retry-After. ntfy allows a burst of 30 (one more per
// minute); Skirl allows 10 per 10 minutes (docs/specs/M2.md).
func TestAuthFailureLimit(t *testing.T) {
	base, f := limitTarget(t)
	wrong := basic(f.adminUser, "wrong-"+f.adminPassword)
	failures := 0
	var r response
	for ; failures <= 40; failures++ {
		if r = doAt(t, base, http.MethodGet, "/"+topicPrivate+"/json?poll=1", "", wrong); r.status != 401 {
			break
		}
	}
	wantError(t, r, 429, 42909)
	if r.header.Get("Retry-After") == "" {
		t.Error("no Retry-After")
	}
	t.Logf("refused after %d failed attempts in this run, Retry-After %s s", failures, r.header.Get("Retry-After"))
	switch {
	case inProcess && failures != 10:
		t.Errorf("Skirl refused after %d failures, want 10", failures)
	case onNtfy && failures > 30: // fewer if other tests failed logins already
		t.Errorf("ntfy refused after %d failures; its documented burst is 30", failures)
	}
	for name, h := range map[string]map[string]string{"right password": basic(f.adminUser, f.adminPassword), "token": bearer(f.adminToken)} {
		if r := doAt(t, base, http.MethodGet, "/"+topicPrivate+"/json?poll=1", "", h); r.status != 429 {
			t.Errorf("%s after the limit: %d", name, r.status)
		}
	}
	if r := doAt(t, base, http.MethodGet, "/"+topicPublic+"/json?poll=1", "", anon); r.status != 200 {
		t.Errorf("no credentials after the limit: %d (only credential checks are limited)", r.status)
	}
}

// 61 rapid anonymous requests: the 61st is ntfy's 429 42901. The golden
// containers raise ntfy's request limit, so this runs in-process only; the
// golden run's notes record ntfy's answer at its defaults.
func TestAnonymousRequestLimit(t *testing.T) {
	if !inProcess {
		t.Skip("needs a server at default request limits")
	}
	base, _ := limitTarget(t)
	for i := 1; i <= 60; i++ {
		if r := doAt(t, base, http.MethodPost, "/"+topicPrivate, "x", anon); r.status != 403 {
			t.Fatalf("request %d: %d %s", i, r.status, r.body)
		}
	}
	r := doAt(t, base, http.MethodPost, "/"+topicPrivate, "x", anon)
	wantError(t, r, 429, 42901)
	if r.header.Get("Retry-After") != "5" {
		t.Errorf("Retry-After %q, want 5", r.header.Get("Retry-After"))
	}
}
