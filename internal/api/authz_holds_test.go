// SPDX-License-Identifier: AGPL-3.0-only

package api

// SEC1 AUTHZ: what was attacked and held (coverage, not findings). Each
// subtest is an attempt by attackers 2-5 that the code refuses today; it
// fails if that ever stops being true.

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestSEC1_AUTHZ_Holds(t *testing.T) {
	t.Run("scheduled-id-of-another-topic", func(t *testing.T) {
		w := newAZWorld(t)
		// nora may send to pub; the id is of a message waiting in priv.
		rec := w.hs.api(http.MethodDelete, "/api/v1/topics/pub/scheduled/"+w.sched["priv"], "", w.cookie("nora"))
		if rec.Code != 404 {
			t.Errorf("cancel another topic's scheduled message through pub: %d %s", rec.Code, rec.Body)
		}
	})
	t.Run("lists-show-only-usable-topics", func(t *testing.T) {
		w := newAZWorld(t)
		for _, c := range []struct {
			who  map[string]string
			want []string
			not  []string
		}{
			{w.cookie("nora"), []string{`"pub"`}, []string{`"priv"`, `"granted"`}},
			{azBearer(w.secrets["tok-publish"]), []string{`"granted"`}, []string{`"priv"`, `"pub"`}},
		} {
			body := w.hs.api(http.MethodGet, "/api/v1/topics", "", c.who).Body.String()
			for _, s := range c.want {
				if !strings.Contains(body, s) {
					t.Errorf("list lacks %s: %s", s, body)
				}
			}
			for _, s := range c.not {
				if strings.Contains(body, `"name":`+s) {
					t.Errorf("list shows %s: %s", s, body)
				}
			}
		}
		inbox := w.hs.api(http.MethodGet, "/api/v1/messages?limit=100", "", w.cookie("nora")).Body.String()
		if strings.Contains(inbox, "hello priv") || strings.Contains(inbox, "hello granted") {
			t.Errorf("nora's inbox holds a private message: %s", inbox)
		}
	})
	t.Run("events-stream-hears-nothing-of-unreadable-topics", func(t *testing.T) {
		w := newAZWorld(t)
		srv := w.hs.serve()
		l := azOpen(t, srv.URL+"/api/v1/events", w.cookie("nora"))
		admin := w.cookie("admin")
		w.hs.api(http.MethodPost, "/api/v1/topics/priv/capture", "", admin)
		w.hs.publish("granted", "secret-later", map[string]string{"X-Delay": "1h"})
		w.hs.publish("priv", "secret-now", nil)
		w.hs.publish("pub", "marker-pub", nil)
		if !l.waitFor("marker-pub", 3*time.Second) {
			t.Fatal("no message of pub")
		}
		if l.waitFor(`"priv"`, 1200*time.Millisecond) {
			t.Error("nora's event stream named priv")
		}
	})
	t.Run("topic-and-user-name-case", func(t *testing.T) {
		w := newAZWorld(t)
		if rec := w.hs.do(http.MethodGet, "/GRANTED/json?poll=1", "", azBasic("nora")); rec.Code != 403 {
			t.Errorf("nora reads GRANTED: %d", rec.Code)
		}
		if rec := w.hs.do(http.MethodGet, "/Granted/json?poll=1", "", azBearer(w.secrets["tok-read"])); rec.Code != 200 {
			t.Errorf("gina's token limited to granted reads Granted: %d", rec.Code)
		}
		if rec := w.hs.api(http.MethodPut, "/api/v1/topics/granted/access/NORA", `{"can_read":true}`, w.cookie("mgr")); rec.Code != 200 {
			t.Fatalf("grant NORA: %d %s", rec.Code, rec.Body)
		}
		if rec := w.hs.do(http.MethodGet, "/granted/json?poll=1", "", azBasic("nora")); rec.Code != 200 {
			t.Errorf("a grant to NORA is not nora's: %d", rec.Code)
		}
		if rec := w.hs.api(http.MethodGet, "/api/v1/tokens?user=GINA", "", w.cookie("nora")); rec.Code != 403 {
			t.Errorf("nora lists gina's tokens: %d", rec.Code)
		}
	})
	t.Run("no-push-after-grant-removed", func(t *testing.T) {
		w := newAZWorld(t)
		w.hs.drainPush()
		start := w.fake.count()
		w.hs.publish("granted", "while she may read", nil)
		w.hs.drainPush()
		before := w.fake.count()
		if before == start {
			t.Fatal("control: gina's device got no push while she could read")
		}
		if rec := w.hs.api(http.MethodDelete, "/api/v1/topics/granted/access/gina", "", w.cookie("mgr")); rec.Code != 204 {
			t.Fatalf("revoke: %d", rec.Code)
		}
		w.hs.publish("granted", "after the grant went", nil)
		w.hs.drainPush()
		if n := w.fake.count(); n != before {
			t.Errorf("gina's device was pushed %d time(s) after her grant went", n-before)
		}
	})
	t.Run("deleting-a-person-ends-their-streams-at-once", func(t *testing.T) {
		w := newAZWorld(t)
		srv := w.hs.serve()
		l := azOpen(t, srv.URL+"/granted/json", azBearer(w.secrets["tok-full"]))
		if rec := w.hs.api(http.MethodDelete, "/api/v1/users/"+strconv.FormatInt(w.users["gina"].ID, 10), "", w.cookie("admin")); rec.Code != 204 {
			t.Fatalf("delete: %d", rec.Code)
		}
		w.hs.publish("granted", "after-delete", nil)
		if l.waitFor("after-delete", 1500*time.Millisecond) {
			t.Error("a deleted person's stream still delivered")
		}
	})
	t.Run("another-persons-token-by-secret", func(t *testing.T) {
		w := newAZWorld(t)
		other := w.secrets["own:gina"]
		if rec := w.hs.do(http.MethodPatch, "/v1/account/token", `{"token":"`+other+`","label":"mine"}`, azBasic("nora")); rec.Code != 404 {
			t.Errorf("nora renames gina's token: %d", rec.Code)
		}
		if rec := w.hs.do(http.MethodDelete, "/v1/account/token", "", map[string]string{
			"Authorization": azBasic("nora")["Authorization"], "X-Token": other}); rec.Code != 404 {
			t.Errorf("nora revokes gina's token: %d", rec.Code)
		}
	})
	t.Run("history-after-grant-removed", func(t *testing.T) {
		w := newAZWorld(t)
		w.hs.api(http.MethodDelete, "/api/v1/topics/granted/access/gina", "", w.cookie("mgr"))
		if rec := w.hs.do(http.MethodGet, "/granted/json?poll=1&since=all", "", azBearer(w.secrets["tok-full"])); rec.Code != 403 {
			t.Errorf("since=all after the grant went: %d", rec.Code)
		}
	})
}
