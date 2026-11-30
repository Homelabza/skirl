// SPDX-License-Identifier: AGPL-3.0-only

package dockerwatch

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// The companion follows no redirect (the shape of SEC1 COMP3, found in the
// Wazuh script and checked here too in SEC3): the address a redirect names
// gets nothing, the token included, and the error says what happened.
func TestSenderFollowsNoRedirect(t *testing.T) {
	var reached atomic.Int32
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached.Add(1)
	}))
	defer elsewhere.Close()
	for _, code := range []int{301, 302, 303, 307, 308} {
		redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, elsewhere.URL+"/stolen", code)
		}))
		settings, err := Load(env(map[string]string{"SKIRL_URL": redirect.URL + "/docker", "SKIRL_TOKEN": fakeToken}))
		if err != nil {
			t.Fatal(err)
		}
		s := NewSender(settings, slog.New(slog.NewTextHandler(io.Discard, nil)), "test")
		err = s.post(context.Background(), Notice{})
		redirect.Close()
		if err == nil || !strings.Contains(err.Error(), "redirect") {
			t.Errorf("%d: %v", code, err)
		}
		if p := (permanent{}); errors.As(err, &p) {
			t.Errorf("%d: a redirect drops the notice: %v", code, err)
		}
	}
	if n := reached.Load(); n != 0 {
		t.Errorf("the redirect's target was reached %d times", n)
	}
}

// skirl-docker check follows none either (Help's Privacy page: the
// companion talks only to Docker and to your Skirl), and says so.
func TestCheckFollowsNoRedirect(t *testing.T) {
	var reached atomic.Int32
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached.Add(1)
		_, _ = io.WriteString(w, `{"healthy":true}`)
	}))
	defer elsewhere.Close()
	for _, code := range []int{301, 302, 303, 307, 308} {
		redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, elsewhere.URL+"/v1/health", code)
		}))
		err := skirlHealth(context.Background(), redirect.URL)
		redirect.Close()
		if err == nil || !strings.Contains(err.Error(), "redirect") {
			t.Errorf("%d: %v", code, err)
		}
	}
	if n := reached.Load(); n != 0 {
		t.Errorf("the redirect's target was reached %d times", n)
	}
	if err := skirlHealth(context.Background(), elsewhere.URL); err != nil {
		t.Errorf("a Skirl that answers: %v", err)
	}
}
