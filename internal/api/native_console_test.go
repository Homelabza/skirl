// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"bytes"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/ratelimit"
	"github.com/homelabza/skirl/internal/store"
)

// consoleHarness: an admin, a member "cara" who may create topics and
// created topic "caras", a member "dan" who may not, and "ops-only" made
// by the admin.
func consoleHarness(t *testing.T, opts ...option) (hs *harness, cara, dan map[string]string, caraTok string) {
	t.Helper()
	hs = newHarness(t, opts...)
	_, caraTok = hs.member("cara", auth.NewUser{})
	hs.member("dan", auth.NewUser{NoTopicCreation: true})
	cara, dan = hs.session("cara"), hs.session("dan")
	if rec := hs.api(http.MethodPost, "/api/v1/topics", `{"name":"caras"}`, cara); rec.Code != 201 {
		t.Fatalf("cara's topic: %d %s", rec.Code, rec.Body)
	}
	hs.publish("ops-only", "made by the admin", nil)
	return hs, cara, dan, caraTok
}

func TestTopicRoutesForAdminsAndCreators(t *testing.T) {
	hs, cara, dan, caraTok := consoleHarness(t)
	admin := hs.adminSession()
	anon := map[string]string{}
	tok := bearer(caraTok)

	// Creating: admins and members with the right; never a token.
	for who, c := range map[string]struct {
		header map[string]string
		status int
	}{"anonymous": {anon, 401}, "token": {tok, 403}, "dan": {dan, 403}} {
		if rec := hs.api(http.MethodPost, "/api/v1/topics", `{"name":"x-`+who+`"}`, c.header); rec.Code != c.status {
			t.Errorf("create as %s: %d", who, rec.Code)
		}
	}
	rec := hs.api(http.MethodPost, "/api/v1/topics", `{"name":"pub","display_name":"Public","visibility":"public_read","retention_days":7}`, admin)
	if m := decode(t, rec.Body.Bytes()); rec.Code != 201 || m["visibility"] != "public_read" || m["retention_days"] != float64(7) || m["can_manage"] != true {
		t.Fatalf("admin create: %d %s", rec.Code, rec.Body)
	}
	assertError(t, hs.api(http.MethodPost, "/api/v1/topics", `{"name":"pub"}`, admin), 409, 40975)
	assertError(t, hs.api(http.MethodPost, "/api/v1/topics", `{"name":"inbox"}`, admin), 400, 40010)
	assertError(t, hs.api(http.MethodPost, "/api/v1/topics", `{"name":"bad name"}`, admin), 400, 40009)
	assertError(t, hs.api(http.MethodPost, "/api/v1/topics", `{"name":"r","retention_days":0}`, admin), 400, 40097)

	// Cara runs her topic, and only hers.
	if m := decode(t, hs.api(http.MethodGet, "/api/v1/topics/caras", "", cara).Body.Bytes()); m["can_manage"] != true || m["visibility"] != "private" || m["messages"] != float64(0) {
		t.Fatalf("cara's view %v", m)
	}
	if m := decode(t, hs.api(http.MethodGet, "/api/v1/topics/ops-only", "", admin).Body.Bytes()); m["can_manage"] != true || m["messages"] != float64(1) {
		t.Fatalf("admin's view %v", m)
	}
	_ = hs.api(http.MethodPut, "/api/v1/topics/caras/access/dan", `{"can_read":true}`, cara)
	if m := decode(t, hs.api(http.MethodGet, "/api/v1/topics/caras", "", dan).Body.Bytes()); m["can_manage"] != false || m["messages"] != nil || m["access"] != nil {
		t.Fatalf("a reader sees %v", m)
	}
	_ = hs.api(http.MethodDelete, "/api/v1/topics/caras/access/dan", "", cara)
	routes := []struct{ method, path, body string }{
		{http.MethodGet, "/api/v1/topics/%s/access", ""},
		{http.MethodPut, "/api/v1/topics/%s/access/dan", `{"can_read":true}`},
		{http.MethodDelete, "/api/v1/topics/%s/access/dan", ""},
		{http.MethodPatch, "/api/v1/topics/%s", `{"display_name":"Renamed"}`},
	}
	for _, rt := range routes {
		own := strings.Replace(rt.path, "%s", "caras", 1)
		other := strings.Replace(rt.path, "%s", "ops-only", 1)
		if rec := hs.api(rt.method, own, rt.body, cara); rec.Code >= 300 {
			t.Errorf("cara %s %s: %d %s", rt.method, own, rec.Code, rec.Body)
		}
		if rt.method == http.MethodDelete { // cara's DELETE took the grant away
			_ = hs.api(http.MethodPut, strings.Replace("/api/v1/topics/%s/access/dan", "%s", "caras", 1), `{"can_read":true}`, cara)
		}
		if rec := hs.api(rt.method, own, rt.body, admin); rec.Code >= 300 {
			t.Errorf("admin %s %s: %d", rt.method, own, rec.Code)
		}
		assertError(t, hs.api(rt.method, other, rt.body, cara), 403, 40301)
		assertError(t, hs.api(rt.method, own, rt.body, dan), 403, 40301)
		assertError(t, hs.api(rt.method, own, rt.body, tok), 403, 40301)
		assertError(t, hs.api(rt.method, own, rt.body, anon), 401, 40101)
		// A topic that does not exist looks like one she does not run.
		assertError(t, hs.api(rt.method, strings.Replace(rt.path, "%s", "nope", 1), rt.body, cara), 403, 40301)
	}
	// The access list.
	_ = hs.api(http.MethodPut, "/api/v1/topics/caras/access/dan", `{"can_read":true,"can_publish":true}`, cara)
	list := decodeList(t, hs.api(http.MethodGet, "/api/v1/topics/caras/access", "", cara).Body.String())
	if len(list) != 2 || list[0]["username"] != "cara" || list[1]["username"] != "dan" || list[1]["can_publish"] != true {
		t.Fatalf("access %v", list)
	}
	// Visibility from the creator, and others' topics untouched.
	if m := decode(t, hs.api(http.MethodPatch, "/api/v1/topics/caras", `{"visibility":"public_read"}`, cara).Body.Bytes()); m["visibility"] != "public_read" {
		t.Fatalf("visibility %v", m)
	}
	assertError(t, hs.api(http.MethodDelete, "/api/v1/topics/ops-only", "", cara), 403, 40301)
	assertError(t, hs.api(http.MethodDelete, "/api/v1/topics/caras", "", dan), 403, 40301)
	assertError(t, hs.api(http.MethodDelete, "/api/v1/topics/caras", "", tok), 403, 40301)
	if rec := hs.api(http.MethodDelete, "/api/v1/topics/caras", "", cara); rec.Code != 204 {
		t.Fatalf("cara deletes hers: %d %s", rec.Code, rec.Body)
	}
	assertError(t, hs.api(http.MethodDelete, "/api/v1/topics/nope", "", admin), 404, 40490)
}

// Losing the right to create topics does not take away the ones she made.
func TestCreatorKeepsHerTopicsAfterDemotion(t *testing.T) {
	hs, cara, _, _ := consoleHarness(t)
	u, _ := hs.store.UserByName(t.Context(), hs.ws, "cara")
	no := false
	if _, err := hs.store.UpdateUser(t.Context(), hs.ws, u.ID, store.UserChange{CanCreateTopics: &no}); err != nil {
		t.Fatal(err)
	}
	assertError(t, hs.api(http.MethodPost, "/api/v1/topics", `{"name":"another"}`, cara), 403, 40301)
	if rec := hs.api(http.MethodPatch, "/api/v1/topics/caras", `{"retention_days":3}`, cara); rec.Code != 200 {
		t.Fatalf("patch after demotion: %d %s", rec.Code, rec.Body)
	}
	if rec := hs.api(http.MethodPut, "/api/v1/topics/caras/access/dan", `{"can_read":true}`, cara); rec.Code != 200 {
		t.Fatalf("grant after demotion: %d", rec.Code)
	}
	if rec := hs.api(http.MethodDelete, "/api/v1/topics/caras", "", cara); rec.Code != 204 {
		t.Fatalf("delete after demotion: %d", rec.Code)
	}
}

func TestDeletingATopicEndsItsStreams(t *testing.T) {
	hs := newHarness(t, withKeepalive(time.Hour))
	srv := hs.serve()
	hs.publish("doomed", "one", nil)
	hs.publish("doomed", "two", nil)
	topic := mustTopic(t, hs, "doomed")
	ann, _ := hs.member("ann", auth.NewUser{})
	_ = hs.store.SetGrant(t.Context(), topic.ID, ann.ID, store.Grant{CanRead: true})
	scoped, _, _ := hs.h.auth.CreateToken(t.Context(), auth.NewToken{UserID: ann.ID, Name: "doomed only", Topic: "doomed", Read: true})

	s := hs.openStream(srv, "/doomed/json")
	if s.json()["event"] != "open" {
		t.Fatal("no open event")
	}
	done := make(chan error, 1)
	go func() {
		_, err := io.Copy(io.Discard, s.r)
		done <- err
	}()
	if rec := hs.api(http.MethodDelete, "/api/v1/topics/doomed", "", hs.adminSession()); rec.Code != 204 {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("stream ended with %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the stream stayed open")
	}
	if _, err := hs.store.TopicByName(t.Context(), hs.ws, "doomed"); err == nil {
		t.Fatal("topic still there")
	}
	if n, _ := hs.store.CountMessages(t.Context(), topic.ID); n != 0 {
		t.Fatalf("%d messages left", n)
	}
	// The token scoped to it went with it: it signs in no more.
	assertError(t, hs.do(http.MethodGet, "/doomed/json?poll=1", "", bearer(scoped)), 401, 40101)
}

func TestTokenRoutes(t *testing.T) {
	var logs bytes.Buffer
	hs := newHarness(t, withLog(slog.New(slog.NewTextHandler(&logs, nil))))
	ann, _ := hs.member("ann", auth.NewUser{})
	hs.member("bob", auth.NewUser{})
	annS, bobS := hs.session("ann"), hs.session("bob")
	hs.publish("ops", "x", nil)
	_ = hs.store.SetGrant(t.Context(), mustTopic(t, hs, "ops").ID, ann.ID, store.Grant{CanRead: true, CanPublish: true})

	rec := hs.api(http.MethodPost, "/api/v1/tokens", `{"name":"ops-publish","topic":"ops","can_publish":true,"expires_in":"30d"}`, annS)
	created := decode(t, rec.Body.Bytes())
	secret := created["token"].(string)
	id := num(int64(created["id"].(float64)))
	if strings.Contains(logs.String(), secret) || !strings.Contains(logs.String(), "token created") {
		t.Fatalf("log: %s", logs.String())
	}

	if l := decodeList(t, hs.api(http.MethodGet, "/api/v1/tokens?topic=OPS", "", annS).Body.String()); len(l) != 1 || l[0]["name"] != "ops-publish" {
		t.Fatalf("filter: %v", l)
	}
	if l := decodeList(t, hs.api(http.MethodGet, "/api/v1/tokens?topic=other", "", annS).Body.String()); len(l) != 0 {
		t.Fatalf("filter other: %v", l)
	}
	if m := decode(t, hs.api(http.MethodPatch, "/api/v1/tokens/"+id, `{"name":"renamed"}`, annS).Body.Bytes()); m["name"] != "renamed" {
		t.Fatalf("rename %v", m)
	}
	assertError(t, hs.api(http.MethodPatch, "/api/v1/tokens/"+id, `{"name":""}`, annS), 400, 40093)
	assertError(t, hs.api(http.MethodPatch, "/api/v1/tokens/"+id, `{"name":"x"}`, bobS), 404, 40490)
	assertError(t, hs.api(http.MethodPost, "/api/v1/tokens/"+id+"/rotate", "", bobS), 404, 40490)

	// Rotate: a new secret, the same name, scope, rights and expiry; the
	// old one stops at once.
	rec = hs.api(http.MethodPost, "/api/v1/tokens/"+id+"/rotate", "", annS)
	rot := decode(t, rec.Body.Bytes())
	fresh, _ := rot["token"].(string)
	if rec.Code != 201 || fresh == "" || fresh == secret || rot["name"] != "renamed" || rot["topic"] != "ops" || rot["can_publish"] != true ||
		rot["can_read"] != false || rot["expires_at"] != created["expires_at"] {
		t.Fatalf("rotate: %d %s", rec.Code, rec.Body)
	}
	assertError(t, hs.do(http.MethodPost, "/ops", "old", bearer(secret)), 401, 40101)
	if r := hs.do(http.MethodPost, "/ops", "new", bearer(fresh)); r.Code != 200 {
		t.Fatalf("new token: %d", r.Code)
	}
	assertError(t, hs.api(http.MethodPost, "/api/v1/tokens/"+id+"/rotate", "", annS), 409, 40977)
	if strings.Contains(logs.String(), fresh) {
		t.Fatal("a secret in the log")
	}

	// The admin's list: everyone's, no secrets; revoke any.
	admin := hs.adminSession()
	all := hs.api(http.MethodGet, "/api/v1/admin/tokens", "", admin)
	if strings.Contains(all.Body.String(), fresh) || !strings.Contains(all.Body.String(), `"user":"ann"`) || !strings.Contains(all.Body.String(), `"user":"admin"`) {
		t.Fatalf("admin tokens %s", all.Body)
	}
	newID := num(int64(rot["id"].(float64)))
	assertError(t, hs.api(http.MethodGet, "/api/v1/admin/tokens", "", annS), 403, 40301)
	assertError(t, hs.api(http.MethodDelete, "/api/v1/admin/tokens/"+newID, "", annS), 403, 40301)
	if rec := hs.api(http.MethodDelete, "/api/v1/admin/tokens/"+newID, "", admin); rec.Code != 204 {
		t.Fatalf("admin revoke: %d", rec.Code)
	}
	assertError(t, hs.do(http.MethodPost, "/ops", "revoked", bearer(fresh)), 401, 40101)
}

func TestPeopleAndSessions(t *testing.T) {
	hs := newHarness(t)
	ann, _ := hs.member("ann", auth.NewUser{})
	annS := hs.session("ann")
	admin := hs.adminSession()
	list := decodeList(t, hs.api(http.MethodGet, "/api/v1/users", "", admin).Body.String())
	var row map[string]any
	for _, u := range list {
		if u["username"] == "ann" {
			row = u
		}
	}
	if row == nil || row["last_login_at"] != float64(testNow.Unix()) || row["tokens"] != float64(1) || row["devices"] == nil {
		t.Fatalf("ann's row %v", row)
	}
	assertError(t, hs.api(http.MethodPost, "/api/v1/users/"+num(ann.ID)+"/sessions/revoke", "", annS), 403, 40301)
	if rec := hs.api(http.MethodPost, "/api/v1/users/"+num(ann.ID)+"/sessions/revoke", "", admin); rec.Code != 204 {
		t.Fatalf("revoke: %d", rec.Code)
	}
	assertError(t, hs.api(http.MethodGet, "/api/v1/auth/me", "", annS), 401, 40101)
	// A new person gets the default for creating topics.
	d := hs.h.settings.Get().Defaults
	d.CanCreateTopics = false
	if err := hs.h.settings.SetDefaults(t.Context(), d, "test"); err != nil {
		t.Fatal(err)
	}
	if m := decode(t, hs.api(http.MethodPost, "/api/v1/users", `{"username":"eve","password":"eve-password"}`, admin).Body.Bytes()); m["can_create_topics"] != false {
		t.Fatalf("default not applied: %v", m)
	}
	if m := decode(t, hs.api(http.MethodPost, "/api/v1/users", `{"username":"fay","password":"fay-password","can_create_topics":true}`, admin).Body.Bytes()); m["can_create_topics"] != true {
		t.Fatalf("explicit lost: %v", m)
	}
}

func TestConsoleSettings(t *testing.T) {
	hs := newHarness(t, withLimits(ratelimit.DefaultConfig()))
	admin := hs.adminSession()
	got := decode(t, hs.api(http.MethodGet, "/api/v1/admin/settings", "", admin).Body.Bytes())
	d := got["defaults"].(map[string]any)
	rl := got["rate_limits"].(map[string]any)
	if d["retention_days"] != float64(30) || d["visibility"] != "private" || rl["locked"] != false ||
		rl["values"].(map[string]any)[ratelimit.KeyAnonRequestBurst] != "60" {
		t.Fatalf("settings %v", got)
	}
	// New defaults apply to the next topic made by publishing.
	rec := hs.api(http.MethodPatch, "/api/v1/admin/settings", `{"defaults":{"retention_days":5,"visibility":"public_read","can_create_topics":true}}`, admin)
	if rec.Code != 200 {
		t.Fatalf("patch: %d %s", rec.Code, rec.Body)
	}
	hs.publish("fresh", "x", nil)
	if tp := mustTopic(t, hs, "fresh"); tp.RetentionDays != 5 || tp.Visibility != store.VisibilityPublicRead {
		t.Fatalf("defaults not applied: %+v", tp)
	}
	assertError(t, hs.api(http.MethodPatch, "/api/v1/admin/settings", `{"defaults":{"retention_days":0,"visibility":"private"}}`, admin), 400, 40075)
	// A rate limit applies at once.
	if rec := hs.api(http.MethodPatch, "/api/v1/admin/settings", `{"rate_limits":{"`+ratelimit.KeyAnonRequestBurst+`":"1","`+ratelimit.KeyAnonRequestEvery+`":"1h"}}`, admin); rec.Code != 200 {
		t.Fatalf("limits: %d %s", rec.Code, rec.Body)
	}
	anon := map[string]string{"Authorization": ""}
	if hs.do(http.MethodGet, "/v1/account", "", anon).Code != 200 || hs.do(http.MethodGet, "/v1/account", "", anon).Code != 429 {
		t.Fatal("the new limit did not apply at once")
	}
	assertError(t, hs.api(http.MethodPatch, "/api/v1/admin/settings", `{"rate_limits":{"ratelimit.nope":"1"}}`, admin), 400, 40076)
	assertError(t, hs.api(http.MethodPatch, "/api/v1/admin/settings", `{"rate_limits":{"`+ratelimit.KeyAnonRequestEvery+`":"often"}}`, admin), 400, 40076)
	if e := decode(t, hs.api(http.MethodPatch, "/api/v1/admin/settings", `{"rate_limits":{"`+ratelimit.KeyAnonRequestEvery+`":"5"}}`, admin).Body.Bytes()); !strings.Contains(fmt.Sprint(e["error"]), "5 seconds, 500 ms or 10 minutes") {
		t.Errorf("the refusal names no time as people write it: %v", e)
	}

	// The times as people write them (RC1, the review of PR 31, item 4):
	// shown "1 minute", taken as "2 minutes" or Go's "1m0s", kept as Go
	// writes them (which every release reads).
	limits := func() map[string]any {
		return decode(t, hs.api(http.MethodGet, "/api/v1/admin/settings", "", admin).Body.Bytes())["rate_limits"].(map[string]any)["values"].(map[string]any)
	}
	if v := limits(); v[ratelimit.KeyAnonRequestEvery] != "1 hour" || v[ratelimit.KeyAuthRequestEvery] != "500 ms" ||
		v[ratelimit.KeyAuthTopicEvery] != "1 minute" || v[ratelimit.KeyFailedLoginWindow] != "10 minutes" {
		t.Fatalf("times not shown as people write them: %v", v)
	}
	for in, want := range map[string]struct{ shown, kept string }{"2 minutes": {"2 minutes", "2m0s"}, "1m0s": {"1 minute", "1m0s"}, "90s": {"1 minute 30 seconds", "1m30s"}} {
		rec := hs.api(http.MethodPatch, "/api/v1/admin/settings", `{"rate_limits":{"`+ratelimit.KeyAuthTopicEvery+`":"`+in+`"}}`, admin)
		if rec.Code != 200 || decode(t, rec.Body.Bytes())["rate_limits"].(map[string]any)["values"].(map[string]any)[ratelimit.KeyAuthTopicEvery] != want.shown {
			t.Fatalf("%q: %d %s", in, rec.Code, rec.Body)
		}
		if v := limits()[ratelimit.KeyAuthTopicEvery]; v != want.shown {
			t.Errorf("%q shows as %q, want %q", in, v, want.shown)
		}
		kept, err := hs.store.Settings(t.Context(), hs.h.workspaceID, ratelimit.KeyAuthTopicEvery)
		if err != nil || kept[ratelimit.KeyAuthTopicEvery] != want.kept {
			t.Errorf("%q kept as %q (%v), want %q", in, kept[ratelimit.KeyAuthTopicEvery], err, want.kept)
		}
		if hs.h.limits.Config().Authenticated.TopicEvery.String() != want.kept {
			t.Errorf("%q in force as %v", in, hs.h.limits.Config().Authenticated.TopicEvery)
		}
	}
	for _, rt := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/v1/admin/settings", ""}, {http.MethodPatch, "/api/v1/admin/settings", `{}`},
		{http.MethodGet, "/api/v1/admin/overview", ""}, {http.MethodGet, "/api/v1/admin/deliveries", ""},
	} {
		assertError(t, hs.api(rt.method, rt.path, rt.body, map[string]string{"Authorization": "Bearer " + hs.adminToken}), 403, 40301)
	}

	// --no-rate-limit: shown locked, refused.
	off := newHarness(t)
	oa := off.adminSession()
	if m := decode(t, off.api(http.MethodGet, "/api/v1/admin/settings", "", oa).Body.Bytes()); m["rate_limits"].(map[string]any)["locked"] != true {
		t.Fatalf("not locked: %v", m)
	}
	assertError(t, off.api(http.MethodPatch, "/api/v1/admin/settings", `{"rate_limits":{"`+ratelimit.KeyAnonRequestBurst+`":"5"}}`, oa), 409, 40976)
}

func TestOverviewAndDeliveryLog(t *testing.T) {
	fake := newFakePush(t)
	hs := newHarness(t, withPush(fake))
	admin := hs.adminSession()
	ann, _ := hs.member("ann", auth.NewUser{})
	annS := hs.session("ann")
	// The topic made outright, so no fan-out is in flight when ann's
	// device arrives.
	if rec := hs.api(http.MethodPost, "/api/v1/topics", `{"name":"ops"}`, admin); rec.Code != 201 {
		t.Fatalf("topic: %d", rec.Code)
	}
	_ = hs.store.SetGrant(t.Context(), mustTopic(t, hs, "ops").ID, ann.ID, store.Grant{CanRead: true})
	hs.register(annS, fake.URL+"/push/a")
	m := hs.publish("ops", "pushed", map[string]string{"Title": "Disk full"})
	waitDeliveries(t, hs, annS, m["id"].(string), func(ds []map[string]any) bool { return len(ds) == 1 && ds[0]["status"] == "sent" })

	// RC1, item 2: the topic says how many devices are subscribed to it,
	// whatever their priorities, and apart from that how many a message
	// sent now would be pushed to at each priority, 1 to 5. A topic
	// notified from 4 High only said "0 devices subscribed".
	reach := func(name string, who map[string]string, what string) {
		t.Helper()
		m := decode(t, hs.api(http.MethodGet, "/api/v1/topics/ops", "", who).Body.Bytes())
		if got := fmt.Sprint(m["devices"], " ", m["notified"]); got != what {
			t.Fatalf("%s: devices and notified %s, want %s", name, got, what)
		}
	}
	reach("ann", annS, "1 [1 1 1 1 1]")
	if rec := hs.api(http.MethodPatch, "/api/v1/topics/ops/subscription", `{"min_priority":4}`, annS); rec.Code != 200 {
		t.Fatalf("min_priority: %d %s", rec.Code, rec.Body)
	}
	reach("ann", annS, "1 [0 0 0 1 1]")
	reach("admin", admin, "1 [0 0 0 1 1]")
	// Quiet hours all day, from 5 Urgent: only an urgent one notifies her now.
	quiet := `{"enabled":true,"from":"00:00","to":"00:00","days":[0,1,2,3,4,5,6],"timezone":"UTC","min_priority":5}`
	if rec := hs.api(http.MethodPut, "/api/v1/push/quiet-hours", quiet, annS); rec.Code != 200 {
		t.Fatalf("quiet hours: %d %s", rec.Code, rec.Body)
	}
	reach("ann in quiet hours", annS, "1 [0 0 0 0 1]")
	// A second device of hers that is failing: subscribed, notified at none.
	second, _ := hs.register(annS, fake.URL+"/push/b")
	if err := hs.store.SetDeviceState(t.Context(), int64(second["id"].(float64)), store.DeviceFailing, "gone"); err != nil {
		t.Fatal(err)
	}
	reach("ann, a device failing", annS, "2 [0 0 0 0 1]")
	_ = hs.api(http.MethodPatch, "/api/v1/topics/ops/subscription", `{"muted_until":253402300799}`, annS)
	reach("admin, ann muted", admin, "2 [0 0 0 0 0]")
	o := decode(t, hs.api(http.MethodGet, "/api/v1/admin/overview", "", admin).Body.Bytes())
	if o["users"] != float64(2) || o["topics"] != float64(1) || o["messages_24h"] != float64(1) ||
		o["deliveries_24h"].(map[string]any)["sent"] != float64(1) || o["busiest"].([]any)[0].(map[string]any)["name"] != "ops" {
		t.Fatalf("overview %v", o)
	}
	topics := decodeList(t, hs.api(http.MethodGet, "/api/v1/admin/topics", "", admin).Body.String())
	if len(topics) != 1 || topics[0]["name"] != "ops" || topics[0]["messages"] != float64(1) || topics[0]["subscribers"] != float64(2) ||
		topics[0]["created_by"] != "admin" {
		t.Fatalf("admin topics %v", topics)
	}
	assertError(t, hs.api(http.MethodGet, "/api/v1/admin/topics", "", annS), 403, 40301)
	page := decode(t, hs.api(http.MethodGet, "/api/v1/admin/deliveries", "", admin).Body.Bytes())
	rows := page["rows"].([]any)
	if len(rows) == 0 || rows[0].(map[string]any)["message_title"] != "Disk full" || rows[0].(map[string]any)["user"] != "ann" {
		t.Fatalf("log %v", page)
	}
	for q, want := range map[string]int{"?status=sent": len(rows), "?status=failed": 0, "?user=ann": len(rows), "?user=nobody": 0,
		"?topic=ops": len(rows), "?topic=none": 0, "?limit=1": 1} {
		if got := decode(t, hs.api(http.MethodGet, "/api/v1/admin/deliveries"+q, "", admin).Body.Bytes())["rows"].([]any); len(got) != want {
			t.Errorf("%s: %d rows, want %d", q, len(got), want)
		}
	}
	assertError(t, hs.api(http.MethodGet, "/api/v1/admin/deliveries?status=maybe", "", admin), 400, 40099)
	assertError(t, hs.api(http.MethodGet, "/api/v1/admin/deliveries", "", annS), 403, 40301)
}
