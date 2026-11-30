// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/settings"
	"github.com/homelabza/skirl/internal/store"
)

// SEC2: lock after inactivity, the absolute limit, shared computers, the
// installed app, and a device that lives and dies with its session (DEV1).

// moving is a clock a test moves forward.
type moving struct{ at atomic.Int64 }

func newMoving() *moving {
	m := &moving{}
	m.at.Store(testNow.UnixNano())
	return m
}

func (m *moving) now() time.Time             { return time.Unix(0, m.at.Load()) }
func (m *moving) add(d time.Duration)        { m.at.Add(int64(d)) }
func withMoving(m *moving) option            { return withNow(m.now) }
func displayed(how string) map[string]string { return map[string]string{auth.DisplayHeader: how} }

// signIn signs name (made by hs.member) in, with extra headers and
// "This is a shared computer" when shared; it returns the cookie.
func (hs *harness) signIn(name string, shared bool, header map[string]string) *http.Cookie {
	hs.t.Helper()
	body := `{"username":"` + name + `","password":"` + name + `-password","shared":` + strconv.FormatBool(shared) + `}`
	rec := hs.api(http.MethodPost, "/api/v1/auth/login", body, header)
	if rec.Code != 200 {
		hs.t.Fatalf("login %s: %d %s", name, rec.Code, rec.Body)
	}
	return sessionFrom(hs.t, rec)
}

func (hs *harness) setLock(d time.Duration) {
	hs.t.Helper()
	if err := hs.h.settings.SetSignIn(context.Background(), settings.SignIn{LockAfter: d}, "test"); err != nil {
		hs.t.Fatal(err)
	}
}

func meSession(t *testing.T, rec *httptest.ResponseRecorder) sessionJSON {
	t.Helper()
	var m struct {
		Session *sessionJSON `json:"session"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil || m.Session == nil {
		t.Fatalf("no session in %s: %v", rec.Body, err)
	}
	return *m.Session
}

// TestLockedSessionRefusedEverywhere: a locked session is refused on the
// native API (with whose it is), gets nothing on the ntfy API, and its
// open stream is closed; its device keeps receiving pushes; the password
// brings it back under a new cookie, the old one stays refused.
func TestLockedSessionRefusedEverywhere(t *testing.T) {
	clock := newMoving()
	fake := newFakePush(t)
	hs := newHarness(t, withPush(fake), withMoving(clock), withKeepalive(50*time.Millisecond))
	srv := hs.serve()
	_, annS := annWithDevice(t, hs, fake)
	hs.setLock(15 * time.Minute)
	if rec := hs.api(http.MethodPost, "/api/v1/auth/activity", "", annS); rec.Code != 200 {
		t.Fatalf("activity: %d %s", rec.Code, rec.Body)
	}
	stream := hs.openEvents(srv, annS)
	stream.expect("hello", "{}")
	if ended, _ := stream.ends(150 * time.Millisecond); ended {
		t.Fatal("the stream ended before the lock")
	}

	clock.add(15*time.Minute + time.Second)
	// The stream: closed at its next check, saying "topics" first.
	if ended, last := stream.ends(2 * time.Second); !ended || last != "topics" {
		t.Fatalf("a locked session's stream: ended %v, last %q", ended, last)
	}
	for _, c := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/v1/auth/me", ""},
		{http.MethodGet, "/api/v1/messages", ""},
		{http.MethodGet, "/api/v1/topics", ""},
		{http.MethodGet, "/api/v1/devices", ""},
		{http.MethodGet, "/api/v1/events", ""},
		{http.MethodPost, "/api/v1/auth/activity", ""}, // use cannot be reported once locked
		{http.MethodPost, "/api/v1/messages", `{"topic":"ops","message":"x"}`},
		{http.MethodPost, "/api/v1/tokens", `{"name":"x","can_read":true,"can_publish":true}`},
		{http.MethodGet, "/api/v1/auth/sessions", ""},
	} {
		rec := hs.api(c.method, c.path, c.body, annS)
		assertError(t, rec, 401, 40140)
		if !strings.Contains(rec.Body.String(), `"username":"ann"`) {
			t.Errorf("%s %s: the lock does not say whose session it is: %s", c.method, c.path, rec.Body)
		}
		if rec.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s %s: Cache-Control %q", c.method, c.path, rec.Header().Get("Cache-Control"))
		}
	}
	// The ntfy API never takes a session: the cookie is nobody there.
	for _, path := range []string{"/ops/json?poll=1", "/v1/account"} {
		if rec := hs.do(http.MethodGet, path, "", map[string]string{"Authorization": "", "Cookie": annS["Cookie"]}); rec.Code/100 == 2 && strings.Contains(rec.Body.String(), "before") {
			t.Errorf("ntfy %s with a locked cookie: %d %s", path, rec.Code, rec.Body)
		}
	}
	// Locked is not signed out: the device still gets every message.
	before := fake.count()
	hs.publish("ops", "while locked", map[string]string{"Priority": "5"})
	if !pushedWithin(fake, before, 3*time.Second) {
		t.Fatal("no push to the device of a locked session")
	}

	// The password brings it back, with a new cookie; the device stays.
	assertError(t, hs.api(http.MethodPost, "/api/v1/auth/unlock", `{"password":"wrong-password"}`, annS), 401, 40101)
	rec := hs.api(http.MethodPost, "/api/v1/auth/unlock", `{"password":"ann-password"}`, annS)
	if rec.Code != 200 || meSession(t, rec).LocksIn != 900 {
		t.Fatalf("unlock: %d %s", rec.Code, rec.Body)
	}
	fresh := cookie(sessionFrom(t, rec))
	if fresh["Cookie"] == annS["Cookie"] {
		t.Fatal("the unlock kept the cookie: a copy taken while locked would work again")
	}
	assertError(t, hs.api(http.MethodGet, "/api/v1/auth/me", "", annS), 401, 40101)
	if rec := hs.api(http.MethodGet, "/api/v1/auth/me", "", fresh); rec.Code != 200 {
		t.Fatalf("me after unlock: %d", rec.Code)
	}
	list := decodeList(t, hs.api(http.MethodGet, "/api/v1/devices", "", fresh).Body.String())
	if len(list) != 1 || list[0]["session"] != "this" {
		t.Fatalf("the device after the unlock: %v", list)
	}
	before = fake.count()
	hs.publish("ops", "after unlock", map[string]string{"Priority": "5"})
	if !pushedWithin(fake, before, 3*time.Second) {
		t.Fatal("no push after the unlock")
	}
	// Unlocking with no session at all is a sign-in instead.
	assertError(t, hs.api(http.MethodPost, "/api/v1/auth/unlock", `{"password":"ann-password"}`, nil), 401, 40101)
}

// TestBackgroundRequestsDoNotExtendTheLock: requests of every kind, an
// open stream and its keepalives keep nothing alive; only reported use
// does. Two tabs of one session are one: use in either counts for both,
// and the lock locks both.
func TestBackgroundRequestsDoNotExtendTheLock(t *testing.T) {
	clock := newMoving()
	hs := newHarness(t, withMoving(clock), withKeepalive(30*time.Millisecond))
	srv := hs.serve()
	hs.member("ann", auth.NewUser{})
	hs.setLock(15 * time.Minute)
	annS := cookie(hs.signIn("ann", false, nil))
	tab1 := hs.openEvents(srv, annS)
	tab1.expect("hello", "{}")
	tab2 := hs.openEvents(srv, annS)
	tab2.expect("hello", "{}")
	for range 7 {
		clock.add(2 * time.Minute)
		for _, path := range []string{"/api/v1/auth/me", "/api/v1/messages", "/api/v1/topics", "/api/v1/devices", "/api/v1/push/quiet-hours"} {
			if rec := hs.api(http.MethodGet, path, "", annS); rec.Code != 200 {
				t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
			}
		}
		time.Sleep(40 * time.Millisecond) // a keepalive or two of both streams
	}
	clock.add(time.Minute + time.Second) // 15 minutes since sign-in
	assertError(t, hs.api(http.MethodGet, "/api/v1/messages", "", annS), 401, 40140)
	for i, tab := range []*sse{tab1, tab2} {
		if ended, _ := tab.ends(2 * time.Second); !ended {
			t.Fatalf("tab %d's stream outlived the lock", i+1)
		}
	}

	// Use, reported from one tab, counts for the other.
	bobS := func() map[string]string {
		hs.member("bob", auth.NewUser{})
		return cookie(hs.signIn("bob", false, nil))
	}()
	other := hs.openEvents(srv, bobS)
	other.expect("hello", "{}")
	for range 4 {
		clock.add(10 * time.Minute)
		if rec := hs.api(http.MethodPost, "/api/v1/auth/activity", "", bobS); rec.Code != 200 || meSessionJSON(t, rec).LocksIn != 900 {
			t.Fatalf("activity: %d %s", rec.Code, rec.Body)
		}
	}
	if ended, _ := other.ends(100 * time.Millisecond); ended {
		t.Fatal("the other tab's stream ended although the session is in use")
	}
	if rec := hs.api(http.MethodGet, "/api/v1/messages", "", bobS); rec.Code != 200 {
		t.Fatalf("used every 10 minutes, then: %d %s", rec.Code, rec.Body)
	}
}

func meSessionJSON(t *testing.T, rec *httptest.ResponseRecorder) sessionJSON {
	t.Helper()
	var s sessionJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &s); err != nil {
		t.Fatalf("%s: %v", rec.Body, err)
	}
	return s
}

// TestSharedComputerSignIn: "This is a shared computer" locks after 15
// minutes whatever the settings say, sets a cookie the browser drops when
// it closes, ends once the browser is gone, and refuses notifications.
func TestSharedComputerSignIn(t *testing.T) {
	clock := newMoving()
	fake := newFakePush(t)
	hs := newHarness(t, withPush(fake), withMoving(clock))
	hs.member("ann", auth.NewUser{})
	ck := hs.signIn("ann", true, displayed("standalone")) // shared wins over installed
	if ck.MaxAge != 0 || ck.Expires.Unix() > 0 {
		t.Fatalf("a shared computer's cookie outlives the browser: %+v", ck)
	}
	annS := cookie(ck)
	s := meSession(t, hs.api(http.MethodGet, "/api/v1/auth/me", "", annS))
	if s.Kind != store.SessionShared || s.LockAfter != 900 || s.EndsIn != int64(auth.SharedLifetime/time.Second) {
		t.Fatalf("shared session %+v", s)
	}
	_, code := hs.register(annS, fake.URL+"/push/shared")
	if code != 403 {
		t.Fatalf("notifications on a shared computer: %d", code)
	}
	assertError(t, hs.api(http.MethodPost, local+"/api/v1/devices", `{}`, map[string]string{"Cookie": annS["Cookie"], "Origin": local}), 403, 40385)
	// The tab stays open (its requests say the browser is there), unused.
	for range 3 {
		clock.add(5 * time.Minute)
		hs.api(http.MethodGet, "/api/v1/topics", "", annS)
	}
	assertError(t, hs.api(http.MethodGet, "/api/v1/messages", "", annS), 401, 40140)
	// The browser closed (nothing seen of it since): gone for good.
	clock.add(auth.SharedAway)
	assertError(t, hs.api(http.MethodGet, "/api/v1/messages", "", annS), 401, 40101)
	assertError(t, hs.api(http.MethodPost, "/api/v1/auth/unlock", `{"password":"ann-password"}`, annS), 401, 40101)
}

// TestInstalledAppStaysSignedIn: a session made in the installed app never
// locks and has no absolute limit; its cookie is refreshed. Every other
// ending still ends it, and its device with it.
func TestInstalledAppStaysSignedIn(t *testing.T) {
	clock := newMoving()
	fake := newFakePush(t)
	hs := newHarness(t, withPush(fake), withMoving(clock))
	ann, _ := hs.member("ann", auth.NewUser{})
	hs.setLock(15 * time.Minute)
	if err := hs.store.SetLockAfter(context.Background(), ann.ID, 900); err != nil {
		t.Fatal(err)
	}
	ck := hs.signIn("ann", false, displayed("standalone"))
	if ck.MaxAge != int(auth.CookieLifetime/time.Second) {
		t.Fatalf("installed app's cookie %+v", ck)
	}
	phone := cookie(ck)
	if s := meSession(t, hs.api(http.MethodGet, "/api/v1/auth/me", "", phone)); s.Kind != store.SessionInstalled || s.LockAfter != 0 || s.LocksIn != 0 || s.EndsIn != 0 {
		t.Fatalf("installed session %+v", s)
	}
	hs.publish("ops", "first", nil)
	if err := hs.store.SetGrant(context.Background(), mustTopic(t, hs, "ops").ID, ann.ID, store.Grant{CanRead: true}); err != nil {
		t.Fatal(err)
	}
	if _, code := hs.register(phone, fake.URL+"/push/phone"); code != 201 {
		t.Fatalf("register: %d", code)
	}
	// Two years without use, well past the absolute limit of a browser tab.
	clock.add(2 * 365 * 24 * time.Hour)
	rec := hs.api(http.MethodGet, "/api/v1/messages", "", map[string]string{"Cookie": phone["Cookie"], auth.DisplayHeader: "browser"})
	if rec.Code != 200 {
		t.Fatalf("after two years: %d %s", rec.Code, rec.Body)
	}
	if c := sessionFrom(t, rec); c.MaxAge != int(auth.CookieLifetime/time.Second) {
		t.Fatalf("the cookie was not refreshed: %+v", c)
	}
	before := fake.count()
	hs.publish("ops", "two years on", map[string]string{"Priority": "5"})
	if !pushedWithin(fake, before, 3*time.Second) {
		t.Fatal("no push to the installed app")
	}
	// Sign out everywhere ends it as every session.
	if rec := hs.api(http.MethodPost, "/api/v1/users/"+strconv.FormatInt(ann.ID, 10)+"/sessions/revoke", "", hs.adminSession()); rec.Code != 204 {
		t.Fatalf("revoke: %d", rec.Code)
	}
	assertError(t, hs.api(http.MethodGet, "/api/v1/messages", "", phone), 401, 40101)
	before = fake.count()
	hs.publish("ops", "after", map[string]string{"Priority": "5"})
	if pushedWithin(fake, before, time.Second) {
		t.Fatal("pushed after Sign out everywhere")
	}
}

// TestEveryEndingStopsPushes (DEV1, beyond Sign out everywhere): signing
// out, a password change elsewhere, an admin's password reset, ending a
// session from a sessions list, and the absolute limit each remove the
// session's device on the server at once; signing in again re-registers
// the same browser without asking.
func TestEveryEndingStopsPushes(t *testing.T) {
	for _, c := range []struct {
		name     string
		password string // to sign in again
		end      func(t *testing.T, hs *harness, clock *moving, ann store.User, annS map[string]string)
	}{
		{"sign out", "ann-password", func(t *testing.T, hs *harness, _ *moving, _ store.User, annS map[string]string) {
			if rec := hs.api(http.MethodPost, "/api/v1/auth/logout", "", annS); rec.Code != 204 || rec.Header().Values("Clear-Site-Data") != nil {
				t.Fatalf("logout: %d %v", rec.Code, rec.Header())
			}
		}},
		{"password changed in another session", "ann-new-password", func(t *testing.T, hs *harness, _ *moving, _ store.User, _ map[string]string) {
			other := hs.session("ann")
			if rec := hs.api(http.MethodPost, "/api/v1/auth/password", `{"current":"ann-password","new":"ann-new-password"}`, other); rec.Code != 200 {
				t.Fatalf("password: %d %s", rec.Code, rec.Body)
			}
		}},
		{"password reset by an admin", "a-new-password-1", func(t *testing.T, hs *harness, _ *moving, ann store.User, _ map[string]string) {
			if rec := hs.api(http.MethodPatch, "/api/v1/users/"+strconv.FormatInt(ann.ID, 10), `{"password":"a-new-password-1"}`, hs.adminSession()); rec.Code != 200 {
				t.Fatalf("reset: %d %s", rec.Code, rec.Body)
			}
		}},
		{"ended by an admin", "ann-password", func(t *testing.T, hs *harness, _ *moving, ann store.User, _ map[string]string) {
			admin := hs.adminSession()
			list := decodeList(t, hs.api(http.MethodGet, "/api/v1/users/"+strconv.FormatInt(ann.ID, 10)+"/sessions", "", admin).Body.String())
			if len(list) != 1 || len(list[0]["devices"].([]any)) != 1 {
				t.Fatalf("ann's sessions as the admin sees them: %v", list)
			}
			if rec := hs.api(http.MethodDelete, "/api/v1/users/"+strconv.FormatInt(ann.ID, 10)+"/sessions/"+list[0]["id"].(string), "", admin); rec.Code != 204 {
				t.Fatalf("end: %d %s", rec.Code, rec.Body)
			}
		}},
		{"ended from her other session", "ann-password", func(t *testing.T, hs *harness, _ *moving, _ store.User, annS map[string]string) {
			other := hs.session("ann")
			list := decodeList(t, hs.api(http.MethodGet, "/api/v1/auth/sessions", "", other).Body.String())
			var id string
			for _, s := range list {
				if s["current"] == false {
					id = s["id"].(string)
				}
			}
			if len(list) != 2 || id == "" {
				t.Fatalf("her sessions: %v", list)
			}
			if rec := hs.api(http.MethodDelete, "/api/v1/auth/sessions/"+id, "", other); rec.Code != 204 {
				t.Fatalf("end: %d %s", rec.Code, rec.Body)
			}
			_ = annS
		}},
		{"absolute limit", "ann-password", func(t *testing.T, hs *harness, clock *moving, _ store.User, annS map[string]string) {
			clock.add(auth.BrowserLifetime)
			assertError(t, hs.api(http.MethodGet, "/api/v1/auth/me", "", annS), 401, 40101)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			clock := newMoving()
			fake := newFakePush(t)
			hs := newHarness(t, withPush(fake), withMoving(clock))
			ann, annS := annWithDevice(t, hs, fake)
			c.end(t, hs, clock, ann, annS)
			before := fake.count()
			hs.publish("ops", "after "+c.name, map[string]string{"Priority": "5"})
			if pushedWithin(fake, before, time.Second) {
				t.Fatalf("pushed after %s", c.name)
			}
			if devs, _ := hs.store.ListDevices(context.Background(), hs.ws, ann.ID); len(devs) != 0 {
				t.Fatalf("the device is still on the server after %s", c.name)
			}
			// Signing in again: the browser still holds its subscription and
			// the app registers it again, no permission asked.
			again := cookie(hs.login("ann", c.password))
			if _, code := hs.register(again, fake.URL+"/push/ann-laptop"); code != 201 {
				t.Fatalf("register again: %d", code)
			}
			before = fake.count()
			hs.publish("ops", "signed in again", map[string]string{"Priority": "5"})
			if !pushedWithin(fake, before, 3*time.Second) {
				t.Fatal("no push after signing in again")
			}
		})
	}
}

// TestDevicesOfBeforeTheUpgrade: a device registered before 1.0.0-test.12
// has no session. It keeps working (the owner's phone does not go quiet by
// itself), is tied to a session when the app on it registers again, and is
// ended by Sign out everywhere.
func TestDevicesOfBeforeTheUpgrade(t *testing.T) {
	fake := newFakePush(t)
	hs := newHarness(t, withPush(fake))
	ann, annS := annWithDevice(t, hs, fake)
	ctx := context.Background()
	db, err := sql.Open("sqlite", "file:"+(&url.URL{Path: hs.dbPath}).EscapedPath()+"?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(`DELETE FROM device_sessions`); err != nil {
		t.Fatal(err)
	}
	list := decodeList(t, hs.api(http.MethodGet, "/api/v1/devices", "", annS).Body.String())
	if len(list) != 1 || list[0]["session"] != "none" {
		t.Fatalf("an old device: %v", list)
	}
	// Signing out of one session leaves it: no one knows whose it is.
	other := hs.session("ann")
	if rec := hs.api(http.MethodPost, "/api/v1/auth/logout", "", other); rec.Code != 204 {
		t.Fatal(rec.Code)
	}
	before := fake.count()
	hs.publish("ops", "still", map[string]string{"Priority": "5"})
	if !pushedWithin(fake, before, 3*time.Second) {
		t.Fatal("an old device went quiet when some session ended")
	}
	// The app on it registers again: tied to its session.
	if _, code := hs.register(annS, fake.URL+"/push/ann-laptop"); code != 200 {
		t.Fatalf("register again: %d", code)
	}
	if list := decodeList(t, hs.api(http.MethodGet, "/api/v1/devices", "", annS).Body.String()); list[0]["session"] != "this" {
		t.Fatalf("after registering again: %v", list)
	}
	if _, err := db.Exec(`DELETE FROM device_sessions`); err != nil {
		t.Fatal(err)
	}
	if rec := hs.api(http.MethodPost, "/api/v1/users/"+strconv.FormatInt(ann.ID, 10)+"/sessions/revoke", "", hs.adminSession()); rec.Code != 204 {
		t.Fatal(rec.Code)
	}
	if devs, _ := hs.store.ListDevices(ctx, hs.ws, ann.ID); len(devs) != 0 {
		t.Fatal("Sign out everywhere left an old device")
	}
}

// TestGettingRoundTheSessionRules: the ways round DEV1 and the lock tried
// while building them, kept.
func TestGettingRoundTheSessionRules(t *testing.T) {
	clock := newMoving()
	fake := newFakePush(t)
	hs := newHarness(t, withPush(fake), withMoving(clock))
	ann, annS := annWithDevice(t, hs, fake)
	_, annTok := hs.member("bob", auth.NewUser{})
	hs.setLock(15 * time.Minute)

	// A device registered with a token would belong to no session: refused.
	assertError(t, hs.api(http.MethodPost, local+"/api/v1/devices", `{}`, map[string]string{"Authorization": "Bearer " + annTok, "Origin": local}), 403, 40301)

	// The app claiming "installed" later does not turn a browser tab's
	// session into one that never locks.
	if rec := hs.api(http.MethodGet, "/api/v1/messages", "", map[string]string{"Cookie": annS["Cookie"], auth.DisplayHeader: "standalone"}); rec.Code != 200 {
		t.Fatalf("messages: %d", rec.Code)
	}
	clock.add(15 * time.Minute)
	assertError(t, hs.api(http.MethodGet, "/api/v1/messages", "", map[string]string{"Cookie": annS["Cookie"], auth.DisplayHeader: "standalone"}), 401, 40140)

	// Signing in again over a locked session ends it: one browser, one
	// sign-in, and the locked cookie (copied before) is dead.
	rec := hs.api(http.MethodPost, "/api/v1/auth/login", `{"username":"ann","password":"ann-password"}`, annS)
	if rec.Code != 200 {
		t.Fatalf("login over the locked session: %d %s", rec.Code, rec.Body)
	}
	again := cookie(sessionFrom(t, rec))
	assertError(t, hs.api(http.MethodGet, "/api/v1/auth/me", "", annS), 401, 40101)
	if devs, _ := hs.store.ListDevices(context.Background(), hs.ws, ann.ID); len(devs) != 0 {
		t.Fatal("the replaced session's device stayed")
	}

	// After signing out, the old cookie cannot register the browser again.
	if rec := hs.api(http.MethodPost, "/api/v1/auth/logout", "", again); rec.Code != 204 {
		t.Fatal(rec.Code)
	}
	if _, code := hs.register(again, fake.URL+"/push/ann-laptop"); code != 401 {
		t.Fatalf("registering with a signed-out cookie: %d", code)
	}
	// A member cannot see or end someone else's sessions.
	bobS := hs.session("bob")
	other := cookie(hs.login("ann", "ann-password"))
	assertError(t, hs.api(http.MethodGet, "/api/v1/users/"+strconv.FormatInt(ann.ID, 10)+"/sessions", "", bobS), 403, 40301)
	annList := decodeList(t, hs.api(http.MethodGet, "/api/v1/auth/sessions", "", other).Body.String())
	assertError(t, hs.api(http.MethodDelete, "/api/v1/auth/sessions/"+annList[0]["id"].(string), "", bobS), 404, 40490)
	if rec := hs.api(http.MethodGet, "/api/v1/auth/me", "", other); rec.Code != 200 {
		t.Fatal("bob ended ann's session")
	}
	// A session's public name says nothing of its cookie.
	if id := annList[0]["id"].(string); strings.Contains(other["Cookie"], id) || len(id) != 16 {
		t.Fatalf("session id %q", id)
	}
	// "Lock after" takes only the choices.
	for _, bad := range []string{`{"lock_after":1}`, `{"lock_after":-900}`, `{"lock_after":2592000}`, `{}`} {
		assertError(t, hs.api(http.MethodPut, "/api/v1/auth/lock", bad, other), 400, 40099)
	}
	assertError(t, hs.api(http.MethodPatch, "/api/v1/admin/settings", `{"sign_in":{"lock_after":60}}`, hs.adminSession()), 400, 40099)
	if rec := hs.api(http.MethodPut, "/api/v1/auth/lock", `{"lock_after":3600}`, other); rec.Code != 200 || meSessionJSON(t, rec).LockAfter != 900 {
		t.Fatalf("a longer own choice than the server's: %d %s", rec.Code, rec.Body)
	}
}

// A shorter "Lock after" of one's own that locks the very session setting
// it (unused for longer than the new choice) answers as any request of a
// locked session does: 401 40140 with whose session it is, so the app
// shows its lock screen. It answered 500 (found by SEC3's builder Y).
func TestOwnLockThatLocksThisSession(t *testing.T) {
	clock := newMoving()
	hs := newHarness(t, withMoving(clock))
	hs.member("ann", auth.NewUser{})
	hs.setLock(24 * time.Hour)
	annS := hs.session("ann")
	if rec := hs.api(http.MethodPost, "/api/v1/auth/activity", "", annS); rec.Code != 200 {
		t.Fatalf("activity: %d %s", rec.Code, rec.Body)
	}
	clock.add(20 * time.Minute)
	rec := hs.api(http.MethodPut, "/api/v1/auth/lock", `{"lock_after":900}`, annS)
	assertError(t, rec, 401, 40140)
	if !strings.Contains(rec.Body.String(), `"username":"ann"`) {
		t.Errorf("the answer does not say whose session: %s", rec.Body)
	}
	assertError(t, hs.api(http.MethodGet, "/api/v1/auth/me", "", annS), 401, 40140)
}
