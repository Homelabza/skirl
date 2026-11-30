// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/store"
)

// racingTopics creates every topic as the admin (user 1) just before the
// publisher's own CreateTopic, so the publisher always loses the race.
type racingTopics struct{ store.Store }

func (r racingTopics) CreateTopic(ctx context.Context, t store.Topic, creatorID int64) (store.Topic, bool, error) {
	if _, _, err := r.Store.CreateTopic(ctx, t, 1); err != nil {
		return store.Topic{}, false, err
	}
	return r.Store.CreateTopic(ctx, t, creatorID)
}

func TestPublishLosingTheCreationRaceIsForbidden(t *testing.T) {
	hs := newHarness(t, withStoreWrapper(func(s store.Store) store.Store { return racingTopics{s} }))
	_, tok := hs.member("ann", auth.NewUser{}) // may create topics
	assertError(t, hs.do(http.MethodPost, "/raced", "lost", bearer(tok)), 403, 40301)
	topic := mustTopic(t, hs, "raced")
	if topic.CreatedBy != hs.admin.ID {
		t.Fatalf("topic %+v", topic)
	}
	if rec := hs.do(http.MethodGet, "/raced/json?poll=1", "", nil); strings.Contains(rec.Body.String(), "lost") {
		t.Fatal("the refused message was stored")
	}
	// The admin, who may publish anywhere, is fine after losing a race.
	if rec := hs.do(http.MethodPost, "/raced-too", "won anyway", nil); rec.Code != 200 {
		t.Fatalf("admin after a lost race: %d %s", rec.Code, rec.Body)
	}
}

// streamEnds opens a subscription in one format and reports whether it ends
// within the timeout after change() runs.
func streamEnds(t *testing.T, hs *harness, srv *httptest.Server, format, topic string, header map[string]string, change func()) bool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ended := make(chan error, 1)
	if format == "ws" {
		h := http.Header{}
		for k, v := range header {
			h.Set(k, v)
		}
		conn, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/"+topic+"/ws", &websocket.DialOptions{HTTPHeader: h})
		if resp != nil && resp.Body != nil {
			_ = resp.Body.Close()
		}
		if err != nil {
			t.Fatalf("ws dial: %v", err)
		}
		defer func() { _ = conn.CloseNow() }()
		if _, _, err := conn.Read(ctx); err != nil { // open
			t.Fatal(err)
		}
		go func() {
			for {
				if _, _, err := conn.Read(ctx); err != nil {
					ended <- err
					return
				}
			}
		}()
		change()
		select {
		case err := <-ended:
			if websocket.CloseStatus(err) != websocket.StatusPolicyViolation || !strings.Contains(err.Error(), "access ended") {
				t.Errorf("ws closed with %v, want policy violation %q", err, "access ended")
			}
			return true
		case <-time.After(2 * time.Second):
			return false
		}
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/"+topic+"/"+format, nil)
	for k, v := range header {
		req.Header.Set(k, v)
	}
	hs.authorize(req, header)
	resp, err := http.DefaultClient.Do(req) //nolint:bodyclose // closed by the defer below; the goroutine only reads it
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%s: %d", format, resp.StatusCode)
	}
	first := make([]byte, 1)
	if _, err := resp.Body.Read(first); err != nil { // the open event has arrived
		t.Fatal(err)
	}
	go func() {
		_, err := io.Copy(io.Discard, resp.Body)
		ended <- err
	}()
	change()
	select {
	case err := <-ended:
		if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Errorf("%s: %v", format, err)
		}
		return true
	case <-time.After(2 * time.Second):
		return false
	}
}

// Access is checked again at every keepalive; a stream whose caller lost
// access ends, in every format.
func TestOpenStreamsEndWhenAccessEnds(t *testing.T) {
	hs := newHarness(t, withKeepalive(40*time.Millisecond))
	srv := hs.serve()
	ctx := context.Background()
	n := 0
	setup := func() (store.User, string, store.Topic) {
		n++
		name := "rc" + itoa36(n)
		u, tok := hs.member(name, auth.NewUser{})
		hs.publish(name, "x", nil)
		tp := mustTopic(t, hs, name)
		if err := hs.store.SetGrant(ctx, tp.ID, u.ID, store.Grant{CanRead: true}); err != nil {
			t.Fatal(err)
		}
		return u, tok, tp
	}
	for _, format := range []string{"json", "sse", "raw", "ws"} {
		t.Run("token revoked/"+format, func(t *testing.T) {
			u, tok, tp := setup()
			list, _ := hs.store.ListTokens(ctx, hs.ws, u.ID)
			if !streamEnds(t, hs, srv, format, tp.Name, bearer(tok), func() { _ = hs.store.RevokeToken(ctx, hs.ws, list[0].ID, 1) }) {
				t.Fatal("stream still open after the token was revoked")
			}
		})
		t.Run("user disabled/"+format, func(t *testing.T) {
			u, _, tp := setup()
			if !streamEnds(t, hs, srv, format, tp.Name, basicAuth(u.Username, u.Username+"-password"), func() {
				if _, err := hs.h.auth.DisableUser(ctx, u.ID); err != nil {
					t.Error(err)
				}
			}) {
				t.Fatal("stream still open after the user was disabled")
			}
		})
		t.Run("password changed/"+format, func(t *testing.T) {
			u, _, tp := setup()
			if !streamEnds(t, hs, srv, format, tp.Name, basicAuth(u.Username, u.Username+"-password"), func() {
				if err := hs.h.auth.SetPassword(ctx, u.ID, u.Username+"-password-2", ""); err != nil {
					t.Error(err)
				}
			}) {
				t.Fatal("stream opened with a password still open after the password changed")
			}
		})
		t.Run("grant removed/"+format, func(t *testing.T) {
			u, tok, tp := setup()
			if !streamEnds(t, hs, srv, format, tp.Name, bearer(tok), func() { _ = hs.store.DeleteGrant(ctx, tp.ID, u.ID) }) {
				t.Fatal("stream still open after the grant was removed")
			}
		})
		t.Run("topic made private/"+format, func(t *testing.T) {
			_, _, tp := setup()
			hs.setVisibility(tp.Name, store.VisibilityPublicRead)
			if !streamEnds(t, hs, srv, format, tp.Name, noAuth, func() { hs.setVisibility(tp.Name, store.VisibilityPrivate) }) {
				t.Fatal("anonymous stream still open after the topic was made private")
			}
		})
	}
	t.Run("nothing changed", func(t *testing.T) {
		_, tok, tp := setup()
		if streamEnds(t, hs, srv, "json", tp.Name, bearer(tok), func() {}) {
			t.Fatal("a stream ended although its access did not change")
		}
	})
}
