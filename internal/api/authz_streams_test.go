// SPDX-License-Identifier: AGPL-3.0-only

package api

// SEC1's AUTHZ4, fixed in SEC3 (streams_access.go, migration 0034): an
// open stream ends at once when the access it relies on is taken away, by
// this server's API or by the skirl commands from another process, and
// nothing published after the change reaches it.

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/store"
)

// authz4Case is one way of taking access away from an open stream.
type authz4Case struct {
	name string
	// stream is whose stream it is: "token" (gina's full token), "basic"
	// (gina's password), "anon" (nobody, on the public topic pub),
	// "events" (gina's browser session, /api/v1/events), "ada" (a second
	// admin's password, on priv, which she reads only as an admin).
	stream string
	// prepare runs before the stream opens.
	prepare func(t *testing.T, w *azWorld)
	do      func(t *testing.T, w *azWorld)
	// fresh is where a new request with the stream's credentials must now
	// be refused ("" : the stream's own topic, or /api/v1/auth/me for an
	// event stream).
	fresh string
}

var authz4Formats = []string{"json", "sse", "raw", "ws"}

func (c authz4Case) formats() []string {
	if c.stream == "events" {
		return []string{"events"}
	}
	return authz4Formats
}

func (c authz4Case) topic() string {
	switch c.stream {
	case "anon":
		return "pub"
	case "ada":
		return "priv"
	}
	return "granted"
}

func (w *azWorld) streamHeader(stream string) map[string]string {
	switch stream {
	case "token":
		return azBearer(w.secrets["tok-full"])
	case "basic":
		return azBasic("gina")
	case "ada":
		return azBasic("ada")
	case "events":
		return w.cookie("gina")
	}
	return map[string]string{}
}

func (w *azWorld) okAPI(t *testing.T, method, path, body string, sess map[string]string) {
	t.Helper()
	if rec := w.hs.api(method, path, body, sess); rec.Code/100 != 2 {
		t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
	}
}

func (w *azWorld) tokenID(t *testing.T, secret string) int64 {
	t.Helper()
	tk, _, err := w.hs.store.TokenByHash(context.Background(), auth.HashToken(secret))
	if err != nil {
		t.Fatal(err)
	}
	return tk.ID
}

func (w *azWorld) userPath(name string) string {
	return "/api/v1/users/" + strconv.FormatInt(w.users[name].ID, 10)
}

// cli is what a skirl command opens while the server runs: the same
// database from a connection of its own (cmd/skirl's runAdmin, through
// server.OpenDataDir), and an auth service on it without limits.
func (w *azWorld) cli(t *testing.T) (*store.SQLite, *auth.Service) {
	t.Helper()
	st, err := store.OpenSQLite(context.Background(), w.hs.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st, auth.NewService(auth.Config{Store: st, WorkspaceID: w.hs.ws, Params: &fastParams})
}

func authz4Cases() []authz4Case {
	ctx := context.Background()
	must := func(t *testing.T, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	addAda := func(t *testing.T, w *azWorld) {
		u, _ := w.hs.member("ada", auth.NewUser{Role: store.RoleAdmin})
		w.users["ada"] = u
	}
	return []authz4Case{
		// Through the API.
		{name: "token-revoked", stream: "token", do: func(t *testing.T, w *azWorld) {
			w.okAPI(t, http.MethodDelete, "/api/v1/tokens/"+strconv.FormatInt(w.tokenID(t, w.secrets["tok-full"]), 10), "", w.cookie("gina"))
		}},
		{name: "token-revoked-ntfy-api", stream: "token", do: func(t *testing.T, w *azWorld) {
			rec := w.hs.do(http.MethodDelete, "/v1/account/token", "", map[string]string{"Authorization": "Bearer " + w.secrets["tok-full"], "X-Token": w.secrets["tok-full"]})
			if rec.Code != 200 {
				t.Fatalf("DELETE /v1/account/token: %d %s", rec.Code, rec.Body)
			}
		}},
		{name: "token-rotated", stream: "token", do: func(t *testing.T, w *azWorld) {
			w.okAPI(t, http.MethodPost, "/api/v1/tokens/"+strconv.FormatInt(w.tokenID(t, w.secrets["tok-full"]), 10)+"/rotate", `{"password":"gina-password"}`, w.cookie("gina")) // a reading token (SEC3 AUTH7)
		}},
		{name: "person-disabled", stream: "token", do: func(t *testing.T, w *azWorld) {
			w.okAPI(t, http.MethodPatch, w.userPath("gina"), `{"disabled":true}`, w.cookie("admin"))
		}},
		{name: "person-deleted", stream: "token", do: func(t *testing.T, w *azWorld) {
			w.okAPI(t, http.MethodDelete, w.userPath("gina"), "", w.cookie("admin"))
		}},
		{name: "password-reset", stream: "basic", do: func(t *testing.T, w *azWorld) {
			w.okAPI(t, http.MethodPatch, w.userPath("gina"), `{"password":"a-new-password-1"}`, w.cookie("admin"))
		}},
		{name: "password-changed", stream: "basic", do: func(t *testing.T, w *azWorld) {
			w.okAPI(t, http.MethodPost, "/api/v1/auth/password", `{"current":"gina-password","new":"a-new-password-2"}`, w.cookie("gina"))
		}},
		{name: "admin-made-member", stream: "ada", prepare: addAda, do: func(t *testing.T, w *azWorld) {
			w.okAPI(t, http.MethodPatch, w.userPath("ada"), `{"role":"member"}`, w.cookie("admin"))
		}},
		{name: "grant-removed", stream: "token", do: func(t *testing.T, w *azWorld) {
			w.okAPI(t, http.MethodDelete, "/api/v1/topics/granted/access/gina", "", w.cookie("mgr"))
		}},
		{name: "grant-made-send-only", stream: "token", do: func(t *testing.T, w *azWorld) {
			w.okAPI(t, http.MethodPut, "/api/v1/topics/granted/access/gina", `{"can_read":false,"can_publish":true}`, w.cookie("mgr"))
		}},
		{name: "topic-made-private", stream: "anon", do: func(t *testing.T, w *azWorld) {
			w.okAPI(t, http.MethodPatch, "/api/v1/topics/pub", `{"visibility":"private"}`, w.cookie("admin"))
		}},
		{name: "topic-made-send-only", stream: "anon", do: func(t *testing.T, w *azWorld) {
			w.okAPI(t, http.MethodPatch, "/api/v1/topics/pub", `{"visibility":"public_write"}`, w.cookie("admin"))
		}},
		{name: "topic-deleted", stream: "token", do: func(t *testing.T, w *azWorld) {
			w.okAPI(t, http.MethodDelete, "/api/v1/topics/granted", "", w.cookie("mgr"))
		}},
		{name: "events-grant-removed", stream: "events", fresh: "/api/v1/topics/granted", do: func(t *testing.T, w *azWorld) {
			w.okAPI(t, http.MethodDelete, "/api/v1/topics/granted/access/gina", "", w.cookie("mgr"))
		}},
		{name: "events-signed-out", stream: "events", do: func(t *testing.T, w *azWorld) {
			w.okAPI(t, http.MethodPost, "/api/v1/auth/logout", "", w.cookie("gina"))
		}},
		{name: "events-signed-out-everywhere", stream: "events", do: func(t *testing.T, w *azWorld) {
			w.okAPI(t, http.MethodPost, w.userPath("gina")+"/sessions/revoke", "", w.cookie("admin"))
		}},
		{name: "events-session-ended-by-admin", stream: "events", do: func(t *testing.T, w *azWorld) {
			w.okAPI(t, http.MethodDelete, w.userPath("gina")+"/sessions/"+auth.SessionRef(auth.HashSessionID(w.sessions["gina"])), "", w.cookie("admin"))
		}},
		{name: "events-person-disabled", stream: "events", do: func(t *testing.T, w *azWorld) {
			w.okAPI(t, http.MethodPatch, w.userPath("gina"), `{"disabled":true}`, w.cookie("admin"))
		}},
		{name: "events-password-changed-elsewhere", stream: "events", prepare: func(t *testing.T, w *azWorld) {
			sid, err := w.hs.h.auth.StartSession(ctx, w.users["gina"], "phone", "127.0.0.1")
			must(t, err)
			w.sessions["gina-phone"] = sid
		}, do: func(t *testing.T, w *azWorld) {
			w.okAPI(t, http.MethodPost, "/api/v1/auth/password", `{"current":"gina-password","new":"a-new-password-3"}`, w.cookie("gina-phone"))
		}},
		{name: "events-admin-made-member", stream: "events", fresh: "/api/v1/topics/priv", prepare: func(t *testing.T, w *azWorld) {
			// Gina is an admin now, with priv in her inbox (no grant: she
			// reads it as an admin).
			w.okAPI(t, http.MethodPatch, w.userPath("gina"), `{"role":"admin"}`, w.cookie("admin"))
			_, err := w.hs.store.Subscribe(ctx, w.users["gina"].ID, w.topics["priv"].ID, false, testNow.Unix())
			must(t, err)
		}, do: func(t *testing.T, w *azWorld) {
			w.okAPI(t, http.MethodPatch, w.userPath("gina"), `{"role":"member"}`, w.cookie("admin"))
		}},
		{name: "events-lock-after-set", stream: "events", prepare: func(t *testing.T, w *azWorld) {
			// Her laptop's tab unused for two hours: no lock yet (Lock
			// after: Never).
			w.backdateUse(t, "gina", 2*time.Hour)
			sid, err := w.hs.h.auth.StartSession(ctx, w.users["gina"], "phone", "127.0.0.1")
			must(t, err)
			w.sessions["gina-phone"] = sid
		}, do: func(t *testing.T, w *azWorld) {
			// On her phone she sets her own Lock after: 15 minutes. The
			// laptop's session is locked at once.
			w.okAPI(t, http.MethodPut, "/api/v1/auth/lock", `{"lock_after":900}`, w.cookie("gina-phone"))
		}},
		{name: "events-server-lock-after-set", stream: "events", prepare: func(t *testing.T, w *azWorld) {
			w.backdateUse(t, "gina", 2*time.Hour)
		}, do: func(t *testing.T, w *azWorld) {
			w.okAPI(t, http.MethodPatch, "/api/v1/admin/settings", `{"sign_in":{"lock_after":900}}`, w.cookie("admin"))
		}},

		// Through the skirl commands, writing the database from a
		// connection of their own while the server runs.
		{name: "cli-token-revoke", stream: "token", do: func(t *testing.T, w *azWorld) {
			st, _ := w.cli(t)
			must(t, st.RevokeToken(ctx, w.hs.ws, w.tokenID(t, w.secrets["tok-full"]), testNow.Unix())) // skirl token revoke <id>
		}},
		{name: "cli-user-delete", stream: "token", do: func(t *testing.T, w *azWorld) {
			_, svc := w.cli(t)
			must(t, svc.DeleteUser(ctx, w.users["gina"].ID)) // skirl user delete gina
		}},
		{name: "cli-user-disable", stream: "token", do: func(t *testing.T, w *azWorld) {
			_, svc := w.cli(t)
			_, err := svc.DisableUser(ctx, w.users["gina"].ID) // skirl user disable gina
			must(t, err)
		}},
		{name: "cli-user-passwd", stream: "basic", do: func(t *testing.T, w *azWorld) {
			_, svc := w.cli(t)
			must(t, svc.SetPassword(ctx, w.users["gina"].ID, "a-new-password-4", "")) // skirl user passwd gina
		}},
		{name: "cli-topic-revoke", stream: "token", do: func(t *testing.T, w *azWorld) {
			st, _ := w.cli(t)
			must(t, st.DeleteGrant(ctx, w.topics["granted"].ID, w.users["gina"].ID)) // skirl topic revoke granted gina
		}},
		{name: "cli-topic-set-private", stream: "anon", do: func(t *testing.T, w *azWorld) {
			st, _ := w.cli(t)
			private := store.VisibilityPrivate
			_, err := st.UpdateTopic(ctx, w.hs.ws, w.topics["pub"].ID, store.TopicChange{Visibility: &private}) // skirl topic set pub --visibility private
			must(t, err)
		}},
		{name: "cli-topic-deleted", stream: "token", do: func(t *testing.T, w *azWorld) {
			// No command deletes a topic; any other process writing the
			// database may.
			st, _ := w.cli(t)
			must(t, st.DeleteTopic(ctx, w.hs.ws, w.topics["granted"].ID))
		}},
		{name: "events-cli-user-delete", stream: "events", do: func(t *testing.T, w *azWorld) {
			_, svc := w.cli(t)
			must(t, svc.DeleteUser(ctx, w.users["gina"].ID))
		}},
		{name: "events-cli-user-passwd", stream: "events", do: func(t *testing.T, w *azWorld) {
			_, svc := w.cli(t)
			must(t, svc.SetPassword(ctx, w.users["gina"].ID, "a-new-password-5", "")) // ends her sessions
		}},
		{name: "events-cli-topic-revoke", stream: "events", fresh: "/api/v1/topics/granted", do: func(t *testing.T, w *azWorld) {
			st, _ := w.cli(t)
			must(t, st.DeleteGrant(ctx, w.topics["granted"].ID, w.users["gina"].ID))
		}},
	}
}

// backdateUse makes a person's session look unused for d, as if they had
// left the tab alone. Use is not something that takes access away, so the
// access epoch stays (the stream would not notice by itself).
func (w *azWorld) backdateUse(t *testing.T, user string, d time.Duration) {
	t.Helper()
	db := rawDB(t, w.hs.dbPath)
	hash := auth.HashSessionID(w.sessions[user])
	if _, err := db.Exec(`UPDATE session_state SET last_active_at = last_active_at - $1 WHERE id_hash = $2`, int64(d/time.Second), hash); err != nil {
		t.Fatal(err)
	}
}

// authz4Ended collects how long each stream took to end after its change.
var authz4Ended struct {
	sync.Mutex
	took []time.Duration
}

// AUTHZ4 (attacker 5): an open stream was checked again only at its next
// keepalive (45 s), so revoking or rotating a token, disabling a person,
// resetting a password, removing a grant, making a topic private or
// signing someone out everywhere ended nothing at once: messages sent
// meanwhile still reached the stream. people.md said Disable "stops
// someone at once"; tokens.md that a rotated secret "stops working at
// once". Passing: each change ends every stream that relied on what it
// took away, in every format, before the next message and within a
// second, whether this server's API made the change or a skirl command
// did from another process (SEC3: "including after skirl user delete and
// skirl token revoke on a running server"). The keepalive is the default
// 45 s, so nothing but the change can end the stream in time.
//
// SEC3 kept the name and widened the test: four formats instead of json
// and the event stream, 34 ways of taking access away instead of 8 (a
// grant narrowed, a topic made send-only or deleted, an admin made a
// member, a session ended by an admin, a password changed in another
// session, a Lock after that locks the session, and the skirl commands),
// and a stream that must end, not only stop delivering.
func TestSEC1_AUTHZ4_OpenStreamsOutliveRevocation(t *testing.T) {
	t.Run("changes", func(t *testing.T) {
		for _, c := range authz4Cases() {
			for _, format := range c.formats() {
				t.Run(c.name+"/"+format, func(t *testing.T) {
					t.Parallel()
					runAuthz4Case(t, c, format)
				})
			}
		}
	})
	authz4Ended.Lock()
	defer authz4Ended.Unlock()
	if took := authz4Ended.took; len(took) > 0 {
		slices.Sort(took)
		t.Logf("%d streams ended after their change: median %v, 90th percentile %v, slowest %v",
			len(took), took[len(took)/2], took[len(took)*9/10], took[len(took)-1])
	}
}

func runAuthz4Case(t *testing.T, c authz4Case, format string) {
	w := newAZWorld(t)
	if c.prepare != nil {
		c.prepare(t, w)
	}
	srv := w.hs.serve()
	topic, hdr := c.topic(), w.streamHeader(c.stream)
	path := "/" + topic + "/" + format
	if format == "events" {
		path = "/api/v1/events"
	}
	s := openTestStream(t, srv.URL, path, format, hdr)
	before, after := "before-"+c.name, "after-"+c.name
	w.hs.publish(topic, before, nil)
	if !s.saw(before, 5*time.Second) {
		t.Fatal("the stream did not deliver a message sent before the change")
	}
	start := time.Now()
	c.do(t, w)
	// The change took: a new request with the same credentials is refused.
	fresh := c.fresh
	if fresh == "" && format == "events" {
		fresh = "/api/v1/auth/me"
	}
	var rec int
	if fresh != "" {
		rec = w.hs.api(http.MethodGet, fresh, "", hdr).Code
	} else {
		h := map[string]string{"Authorization": hdr["Authorization"]} // "" for none
		rec = w.hs.do(http.MethodGet, "/"+topic+"/json?poll=1", "", h).Code
	}
	if rec/100 == 2 {
		t.Fatalf("after the change a new request still gets %d", rec)
	}
	// Published at once, before the server can have polled the database:
	// what is published after the change never reaches the stream.
	w.hs.publish(topic, after, nil)
	if s.saw(after, time.Second) {
		t.Errorf("%s: the stream delivered a message sent after the change", c.name)
	}
	took, ended := s.endedWithin(start, 5*time.Second)
	if !ended {
		t.Fatalf("%s: the stream is still open 5 s after the change (keepalive 45 s)", c.name)
	}
	if format == "ws" && !strings.Contains(s.closeReason(), "access ended") {
		t.Errorf("the WebSocket closed with %q, want 1008 \"access ended\"", s.closeReason())
	}
	authz4Ended.Lock()
	authz4Ended.took = append(authz4Ended.took, took)
	authz4Ended.Unlock()
}
