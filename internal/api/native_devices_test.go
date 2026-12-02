// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/store"
)

const local = "http://localhost:8080"

// register posts a device from http://localhost:8080 (an allowed origin).
func (hs *harness) register(sess map[string]string, endpoint string) (map[string]any, int) {
	hs.t.Helper()
	p, a := subKeys(hs.t)
	return hs.registerSub(sess, endpoint, p, a, "")
}

// registerSub posts a device with these keys; extra is more JSON fields
// (`"build":"…"`), or "".
func (hs *harness) registerSub(sess map[string]string, endpoint, p, a, extra string) (map[string]any, int) {
	hs.t.Helper()
	if extra != "" {
		extra = "," + extra
	}
	body := fmt.Sprintf(`{"endpoint":%q,"keys":{"p256dh":%q,"auth":%q},"label":"Chrome on Mac","platform":"macOS","installed":false%s}`, endpoint, p, a, extra)
	h := map[string]string{"Origin": local}
	for k, v := range sess {
		h[k] = v
	}
	rec := hs.api(http.MethodPost, local+"/api/v1/devices", body, h)
	if rec.Code != 201 && rec.Code != 200 {
		return decode(hs.t, rec.Body.Bytes()), rec.Code
	}
	if strings.Contains(rec.Body.String(), p) || strings.Contains(rec.Body.String(), a) || strings.Contains(rec.Body.String(), endpoint) {
		hs.t.Fatalf("device JSON carries the endpoint or keys: %s", rec.Body)
	}
	return decode(hs.t, rec.Body.Bytes()), rec.Code
}

func TestRegisterDevices(t *testing.T) {
	fake := newFakePush(t)
	hs := newHarness(t, withPush(fake))
	hs.member("ann", auth.NewUser{})
	hs.member("bob", auth.NewUser{})
	ann, bob := hs.session("ann"), hs.session("bob")

	rec := hs.api(http.MethodGet, "/api/v1/push/key", "", ann)
	if rec.Code != 200 || len(decode(t, rec.Body.Bytes())["public_key"].(string)) != 87 {
		t.Fatalf("key: %d %s", rec.Code, rec.Body)
	}
	ep := fake.URL + "/push/ann"
	p0, a0 := subKeys(t)
	d, code := hs.registerSub(ann, ep, p0, a0, "")
	if code != 201 || d["state"] != "waiting" || d["origin"] != local || d["label"] != "Chrome on Mac" || d["endpoint_hash"] == "" {
		t.Fatalf("register: %d %v", code, d)
	}
	again, code := hs.registerSub(ann, ep, p0, a0, "")
	if code != 200 || again["id"] != d["id"] {
		t.Fatalf("again: %d %v", code, again)
	}
	// The endpoint alone, with other keys, from another account: refused
	// (SEC3 A2: only the browser has its subscription's keys).
	if body, code := hs.register(bob, ep); code != 409 || body["code"] != float64(40984) {
		t.Fatalf("someone else's endpoint with other keys: %d %v", code, body)
	}
	// The same browser (the same subscription), signed in as bob: the
	// device moves to bob.
	moved, code := hs.registerSub(bob, ep, p0, a0, "")
	if code != 201 {
		t.Fatalf("move: %d %v", code, moved)
	}
	if list := decodeList(t, hs.api(http.MethodGet, "/api/v1/devices", "", ann).Body.String()); len(list) != 0 {
		t.Fatalf("ann still lists %v", list)
	}
	if list := decodeList(t, hs.api(http.MethodGet, "/api/v1/devices", "", bob).Body.String()); len(list) != 1 {
		t.Fatalf("bob lists %v", list)
	}

	// Endpoints are untrusted input.
	for _, c := range []struct{ ep, want string }{
		{"https://127.0.0.1/", `host \"127.0.0.1\" is not a known push service`},
		{"http://fcm.googleapis.com/fcm/send/x", `must use https`},
		{"https://example.com/push", `host \"example.com\" is not a known push service`},
	} {
		body, code := hs.register(ann, c.ep)
		if code != 400 || body["code"] != float64(40080) || !strings.Contains(fmt.Sprint(body["error"]), strings.ReplaceAll(c.want, `\"`, `"`)) {
			t.Errorf("%s: %d %v", c.ep, code, body)
		}
	}
	bad := fmt.Sprintf(`{"endpoint":%q,"keys":{"p256dh":"AAAA","auth":"AAAA"}}`, fake.URL+"/push/x")
	assertError(t, hs.api(http.MethodPost, local+"/api/v1/devices", bad, map[string]string{"Origin": local, "Cookie": ann["Cookie"]}), 400, 40081)

	// The origin must be this server, as reached, over https (or http on localhost).
	p, a := subKeys(t)
	body := fmt.Sprintf(`{"endpoint":%q,"keys":{"p256dh":%q,"auth":%q}}`, fake.URL+"/push/o", p, a)
	for _, c := range []struct{ target, origin string }{
		{local + "/api/v1/devices", ""},                                       // no Origin: not a browser
		{"http://lan.example:8080/api/v1/devices", "http://lan.example:8080"}, // plain HTTP, not this machine
		{"https://notify.example.com/api/v1/devices", "http://notify.example.com"},
	} {
		ck := ann["Cookie"]
		if strings.HasPrefix(c.target, "https:") {
			ck = "__Host-" + ck // the cookie name over HTTPS
		}
		assertError(t, hs.api(http.MethodPost, c.target, body, map[string]string{"Origin": c.origin, "Cookie": ck}), 400, 40082)
	}
	// Another site's page never gets this far.
	assertError(t, hs.api(http.MethodPost, local+"/api/v1/devices", body, map[string]string{"Origin": "http://evil.example", "Cookie": ann["Cookie"]}), 403, 40390)
	rec = hs.api(http.MethodPost, "https://notify.example.com/api/v1/devices", body, map[string]string{"Origin": "https://notify.example.com", "Cookie": "__Host-" + ann["Cookie"]})
	if rec.Code != 201 || decode(t, rec.Body.Bytes())["origin"] != "https://notify.example.com" {
		t.Fatalf("https: %d %s", rec.Code, rec.Body)
	}

	// At most 20 devices.
	for i := 1; i < 20; i++ {
		if _, code := hs.register(ann, fmt.Sprintf("%s/push/many-%d", fake.URL, i)); code != 201 {
			t.Fatalf("device %d: %d", i+1, code)
		}
	}
	body2, code := hs.register(ann, fake.URL+"/push/twenty-first")
	if code != 409 || body2["code"] != float64(40993) {
		t.Fatalf("21st: %d %v", code, body2)
	}
	// Session only.
	_, tok := hs.member("cat", auth.NewUser{})
	assertError(t, hs.api(http.MethodGet, "/api/v1/devices", "", bearer(tok)), 403, 40301)
	assertError(t, hs.api(http.MethodGet, "/api/v1/push/key", "", bearer(tok)), 403, 40301)
}

// SEC4 (CodeQL go/clear-text-logging at writeError's two log lines). The
// flow CodeQL follows: a trusted proxy's X-Forwarded-Host (ForwardedHost)
// becomes requestOrigin's origin, which errOriginInvalid.with puts in the
// error a refused registration is answered with. writeError logs only an
// error that is not an *apiError (errors.As, which CodeQL does not follow),
// so that value is the client's answer and never a log line's, at any
// level; an error that is not one is logged, as a 500 without detail.
func TestSEC4_AnAPIErrorIsAnsweredNotLogged(t *testing.T) {
	var logged bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelDebug}))
	fake := newFakePush(t)
	hs := newHarness(t, withPush(fake), withLog(log))
	hs.member("ann", auth.NewUser{})
	ann := hs.session("ann")
	hs.setProxyTrust(true, "192.0.2.1/32") // httptest's RemoteAddr
	const host = "forwarded-host-not-for-the-log.example"
	p, a := subKeys(t)
	body := fmt.Sprintf(`{"endpoint":%q,"keys":{"p256dh":%q,"auth":%q}}`, fake.URL+"/push/x", p, a)
	rec := hs.api(http.MethodPost, local+"/api/v1/devices", body, map[string]string{
		"Origin": local, "Cookie": ann["Cookie"], "X-Forwarded-Host": host})
	assertError(t, rec, 400, 40082)
	if !strings.Contains(rec.Body.String(), "the Origin header must be http://"+host) {
		t.Fatalf("the answer does not name the forwarded host, so this is not CodeQL's flow: %s", rec.Body)
	}
	if strings.Contains(logged.String(), host) {
		t.Errorf("the log holds the forwarded host:\n%s", logged.String())
	}

	// writeError itself: an *apiError, with detail or wrapped, is not
	// logged; any other error is, and is answered without it.
	logged.Reset()
	for _, err := range []error{errOriginInvalid.with(host), tooMany(errTooManyTests.with(host), time.Second), fmt.Errorf("wrapped: %w", errNoSuchThing.with(host))} {
		writeError(httptest.NewRecorder(), log, httptest.NewRequest(http.MethodGet, "/api/v1/devices", nil), err)
	}
	if logged.Len() != 0 {
		t.Errorf("an *apiError was logged:\n%s", logged.String())
	}
	rec = httptest.NewRecorder()
	writeError(rec, log, httptest.NewRequest(http.MethodGet, "/api/v1/devices", nil), errors.New("disk on fire"))
	if rec.Code != 500 || strings.Contains(rec.Body.String(), "disk") || !strings.Contains(logged.String(), `msg="request failed" method=GET path=/api/v1/devices err="disk on fire"`) {
		t.Errorf("a plain error: %d %s, logged %q", rec.Code, rec.Body, logged.String())
	}
}

func TestDeviceManagement(t *testing.T) {
	fake := newFakePush(t)
	hs := newHarness(t, withPush(fake))
	hs.member("ann", auth.NewUser{})
	hs.member("bob", auth.NewUser{})
	ann, bob := hs.session("ann"), hs.session("bob")
	d, _ := hs.register(ann, fake.URL+"/push/1")
	id := strconv.Itoa(int(d["id"].(float64)))

	rec := hs.api(http.MethodPatch, "/api/v1/devices/"+id, `{"label":"  Work laptop "}`, ann)
	if rec.Code != 200 || decode(t, rec.Body.Bytes())["label"] != "Work laptop" {
		t.Fatalf("rename: %d %s", rec.Code, rec.Body)
	}
	// Someone else's device is not there for them.
	assertError(t, hs.api(http.MethodPatch, "/api/v1/devices/"+id, `{"label":"x"}`, bob), 404, 40490)
	assertError(t, hs.api(http.MethodDelete, "/api/v1/devices/"+id, "", bob), 404, 40490)
	assertError(t, hs.api(http.MethodPost, "/api/v1/devices/"+id+"/test", "", bob), 404, 40490)

	// 410 from the push service: failing, the open tabs are told.
	srv := hs.serve()
	events := hs.openEvents(srv, ann)
	events.expect("hello", "{}")
	fake.mu.Lock()
	fake.codes = []int{410}
	fake.mu.Unlock()
	d2, _ := hs.register(ann, fake.URL+"/push/2")
	events.expect("topics", "{}") // the registration
	id2 := strconv.Itoa(int(d2["id"].(float64)))
	rec = hs.api(http.MethodPost, "/api/v1/devices/"+id2+"/test", "", ann)
	if decode(t, rec.Body.Bytes())["status"] != "failed" {
		t.Fatalf("410 test: %s", rec.Body)
	}
	events.expect("topics", "{}") // turned failing
	list := decodeList(t, hs.api(http.MethodGet, "/api/v1/devices", "", ann).Body.String())
	for _, dv := range list {
		if dv["id"] == d2["id"] && (dv["state"] != "failing" || dv["state_reason"] != "the browser's push registration is gone") {
			t.Fatalf("after 410: %v", dv)
		}
	}

	// A test notification: sent, returned as a delivery row. 6 a minute.
	rec = hs.api(http.MethodPost, "/api/v1/devices/"+id+"/test", "", ann)
	row := decode(t, rec.Body.Bytes())
	if rec.Code != 200 || row["status"] != "sent" || row["device_label"] != "Work laptop" || fake.count() != 2 {
		t.Fatalf("test: %d %v (%d pushes)", rec.Code, row, fake.count())
	}
	if strings.Contains(rec.Body.String(), "receipt") {
		t.Fatalf("receipt in the answer: %s", rec.Body)
	}
	for i := 3; i <= 6; i++ {
		if rec := hs.api(http.MethodPost, "/api/v1/devices/"+id+"/test", "", ann); rec.Code != 200 {
			t.Fatalf("test %d: %d", i, rec.Code)
		}
	}
	rec = hs.api(http.MethodPost, "/api/v1/devices/"+id+"/test", "", ann)
	assertError(t, rec, 429, 42990)
	if rec.Header().Get("Retry-After") == "" {
		t.Fatal("no Retry-After")
	}

	if rec := hs.api(http.MethodDelete, "/api/v1/devices/"+id, "", ann); rec.Code != 204 {
		t.Fatalf("delete: %d", rec.Code)
	}
	events.expect("topics", "{}")
	assertError(t, hs.api(http.MethodDelete, "/api/v1/devices/"+id, "", ann), 404, 40490)
}

func TestReceiptsNeedNoCookie(t *testing.T) {
	fake := newFakePush(t)
	hs := newHarness(t, withPush(fake))
	for _, tok := range []string{strings.Repeat("A", 22), "short", strings.Repeat("x", 300)} {
		if rec := hs.api(http.MethodPost, "/api/v1/receipts/"+tok, "", nil); rec.Code != 204 || rec.Body.Len() != 0 {
			t.Fatalf("receipt %.10s: %d %s", tok, rec.Code, rec.Body)
		}
	}
	// A cross-site browser POST is refused, as for any unsafe /api/v1 request.
	assertError(t, hs.api(http.MethodPost, "/api/v1/receipts/"+strings.Repeat("A", 22), "", map[string]string{"Sec-Fetch-Site": "cross-site"}), 403, 40390)
}

func deliveries(t *testing.T, hs *harness, sess map[string]string, id string) []map[string]any {
	t.Helper()
	rec := hs.api(http.MethodGet, "/api/v1/messages/"+id+"/deliveries", "", sess)
	if rec.Code != 200 {
		t.Fatalf("deliveries: %d %s", rec.Code, rec.Body)
	}
	return decodeList(t, rec.Body.String())
}

func waitDeliveries(t *testing.T, hs *harness, sess map[string]string, id string, cond func([]map[string]any) bool) []map[string]any {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		ds := deliveries(t, hs, sess, id)
		if cond(ds) {
			return ds
		}
		if time.Now().After(deadline) {
			t.Fatalf("deliveries %v", ds)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Publishing pushes to subscribers' devices; mute and the minimum priority
// skip with a reason; a removed grant stops pushes at once.
func TestPublishPushes(t *testing.T) {
	fake := newFakePush(t)
	hs := newHarness(t, withPush(fake))
	ann, _ := hs.member("ann", auth.NewUser{})
	annS := hs.session("ann")
	hs.publish("ops", "first", nil)
	topic := mustTopic(t, hs, "ops")
	if err := hs.store.SetGrant(t.Context(), topic.ID, ann.ID, store.Grant{CanRead: true}); err != nil {
		t.Fatal(err)
	}
	hs.register(annS, fake.URL+"/push/a")
	hs.register(annS, fake.URL+"/push/b")

	m := hs.publish("ops", "pushed", map[string]string{"Priority": "5"})
	ds := waitDeliveries(t, hs, annS, m["id"].(string), func(ds []map[string]any) bool {
		return len(ds) == 2 && ds[0]["status"] == "sent" && ds[1]["status"] == "sent"
	})
	if ds[0]["device_label"] != "Chrome on Mac" {
		t.Fatalf("rows %v", ds)
	}
	// Someone else sees none of ann's rows (they cannot read the message at all).
	hs.member("bob", auth.NewUser{})
	assertError(t, hs.api(http.MethodGet, "/api/v1/messages/"+m["id"].(string)+"/deliveries", "", hs.session("bob")), 403, 40301)

	// Mute: skipped rows, no push.
	before := fake.count()
	rec := hs.api(http.MethodPatch, "/api/v1/topics/ops/subscription", `{"muted_until":253402300799}`, annS)
	tj := decode(t, rec.Body.Bytes())
	if rec.Code != 200 || tj["muted_until"] != float64(253402300799) || tj["min_priority"] != float64(1) {
		t.Fatalf("mute: %d %s", rec.Code, rec.Body)
	}
	m = hs.publish("ops", "muted", map[string]string{"Priority": "5"})
	waitDeliveries(t, hs, annS, m["id"].(string), func(ds []map[string]any) bool {
		return len(ds) == 2 && ds[0]["status"] == "skipped" && ds[0]["reason"] == "muted"
	})
	// Minimum priority 4: a default message is skipped, a 4 is pushed.
	rec = hs.api(http.MethodPatch, "/api/v1/topics/ops/subscription", `{"muted_until":0,"min_priority":4}`, annS)
	if rec.Code != 200 || decode(t, rec.Body.Bytes())["min_priority"] != float64(4) {
		t.Fatalf("min priority: %d %s", rec.Code, rec.Body)
	}
	m = hs.publish("ops", "low", nil)
	waitDeliveries(t, hs, annS, m["id"].(string), func(ds []map[string]any) bool {
		return len(ds) == 2 && ds[1]["reason"] == "below topic minimum"
	})
	if fake.count() != before {
		t.Fatalf("%d pushes sent while muted or below the minimum", fake.count()-before)
	}
	m = hs.publish("ops", "high", map[string]string{"Priority": "4"})
	waitDeliveries(t, hs, annS, m["id"].(string), func(ds []map[string]any) bool { return len(ds) == 2 && ds[0]["status"] == "sent" })

	// Bad settings, and settings for a topic not in the inbox.
	assertError(t, hs.api(http.MethodPatch, "/api/v1/topics/ops/subscription", `{"min_priority":0}`, annS), 400, 40099)
	assertError(t, hs.api(http.MethodPatch, "/api/v1/topics/ops/subscription", `{"muted_until":-1}`, annS), 400, 40099)
	assertError(t, hs.api(http.MethodPatch, "/api/v1/topics/ops/subscription", `{"muted_until":253402300800}`, annS), 400, 40099)
	hs.publish("open", "x", nil)
	hs.setVisibility("open", store.VisibilityPublicRead)
	assertError(t, hs.api(http.MethodPatch, "/api/v1/topics/open/subscription", `{"min_priority":2}`, annS), 409, 40994)
	assertError(t, hs.api(http.MethodPatch, "/api/v1/topics/closed-or-missing/subscription", `{"min_priority":2}`, annS), 403, 40301)

	// The grant goes: the next message makes no row and no push.
	admin := hs.adminSession()
	if rec := hs.api(http.MethodDelete, "/api/v1/topics/ops/access/ann", "", admin); rec.Code != 204 {
		t.Fatalf("revoke: %d", rec.Code)
	}
	before = fake.count()
	m = hs.publish("ops", "after", map[string]string{"Priority": "5"})
	time.Sleep(100 * time.Millisecond)
	ds = deliveries(t, hs, hs.adminSession(), m["id"].(string))
	if len(ds) != 0 || fake.count() != before {
		t.Fatalf("pushed after the grant went: %v, %d", ds, fake.count()-before)
	}
	// Cache: no is not pushed.
	hs.publish("ops", "unstored", map[string]string{"Cache": "no"})
	time.Sleep(50 * time.Millisecond)
	if fake.count() != before {
		t.Fatal("a Cache: no message was pushed")
	}
	_ = json.Valid
}
