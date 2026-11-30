// SPDX-License-Identifier: AGPL-3.0-only

package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/store"
)

// SEC2: lock after inactivity, the absolute limit, shared computers and the
// installed app (sessions.go).

// lockEnv is newEnv with the server's "Lock after" in lock.
func lockEnv(t *testing.T, lock *time.Duration) *env {
	t.Helper()
	e := newEnv(t)
	p := fastParams
	e.svc = NewService(Config{Store: e.st, WorkspaceID: e.ws, Params: &p, Limits: e.lim, Now: func() time.Time { return e.now },
		LockAfter: func() time.Duration { return *lock }})
	return e
}

func (e *env) native(sid string, display string) (Identity, SessionInfo) {
	e.t.Helper()
	r := httptest.NewRequest(http.MethodGet, "/api/v1/messages", nil)
	if display != "" {
		r.Header.Set(DisplayHeader, display)
	}
	id, info, err := e.svc.Native(context.Background(), r, sid, addr)
	if err != nil {
		e.t.Fatal(err)
	}
	return id, info
}

func (e *env) start(kind string) (string, SessionInfo) {
	e.t.Helper()
	sid, info, err := e.svc.StartSessionOf(context.Background(), e.member, kind, "ua", "192.0.2.7")
	if err != nil {
		e.t.Fatal(err)
	}
	return sid, info
}

func TestLockAfterInactivity(t *testing.T) {
	lock := 15 * time.Minute
	e := lockEnv(t, &lock)
	ctx := context.Background()
	sid, info := e.start(store.SessionBrowser)
	if info.LockAfter != lock || !info.LocksAt.Equal(e.now.Add(lock)) || info.MaxAge != int(BrowserLifetime/time.Second) {
		t.Fatalf("new session: %+v", info)
	}
	// Requests of every kind, every 5 minutes: none of them is use.
	for range 2 {
		e.now = e.now.Add(5 * time.Minute)
		if id, _ := e.native(sid, "browser"); id.Anonymous() {
			t.Fatal("locked too soon")
		}
		if _, err := e.svc.Recheck(ctx, Identity{User: &e.member, SessionHash: HashSessionID(sid)}, nil); err != nil {
			t.Fatalf("a stream's keepalive: %v", err)
		}
	}
	e.now = e.now.Add(5 * time.Minute)
	id, info := e.native(sid, "browser")
	if !id.Anonymous() || !info.Locked || info.Hash != HashSessionID(sid) || info.User.ID != e.member.ID {
		t.Fatalf("after 15 minutes of background requests only: %+v %+v", id, info)
	}
	if _, err := e.svc.CheckSession(ctx, HashSessionID(sid)); !errors.Is(err, ErrSessionLocked) {
		t.Fatalf("check: %v", err)
	}
	if _, err := e.svc.Recheck(ctx, Identity{User: &e.member, SessionHash: HashSessionID(sid)}, nil); !errors.Is(err, ErrAccessEnded) {
		t.Fatalf("a locked session's stream goes on: %v", err)
	}

	// The password brings it back, under a new id; the old one is gone.
	if _, _, err := e.svc.Unlock(ctx, info, "wrong-password", addr); !errors.Is(err, ErrInvalidCredentials) || e.lim.names[addr.String()+" ann"] != 1 {
		t.Fatalf("wrong password: %v, counted %d", err, e.lim.names[addr.String()+" ann"])
	}
	nsid, ninfo, err := e.svc.Unlock(ctx, info, "member-password", addr)
	if err != nil || nsid == sid || ninfo.Locked || !ninfo.Resend || ninfo.Kind != store.SessionBrowser {
		t.Fatalf("unlock: %+v %v", ninfo, err)
	}
	if id, _ := e.native(sid, ""); !id.Anonymous() {
		t.Fatal("the old cookie works after the unlock")
	}
	if id, _ := e.native(nsid, ""); id.UserID() != e.member.ID {
		t.Fatal("the new cookie does not work")
	}
	// Use moves the lock; nothing else does.
	_, info = e.native(nsid, "")
	for range 4 {
		e.now = e.now.Add(10 * time.Minute)
		var err error
		if info, err = e.svc.Active(ctx, info); err != nil {
			t.Fatal(err)
		}
		if id, _ := e.native(nsid, ""); id.Anonymous() {
			t.Fatal("locked although used every 10 minutes")
		}
	}
	// The absolute limit still holds for a session used all the time.
	created := e.now.Add(-40 * time.Minute)
	for e.now.Before(created.Add(BrowserLifetime)) {
		e.now = e.now.Add(10 * time.Minute)
		if _, err := e.svc.Active(ctx, info); err != nil {
			t.Fatal(err)
		}
	}
	if id, info := e.native(nsid, ""); !id.Anonymous() || info.Hash != "" {
		t.Fatalf("used every 10 minutes, still signed in past %v: %+v", BrowserLifetime, info)
	}
	if _, _, err := e.st.SessionByHash(ctx, HashSessionID(nsid)); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("an ended session stays: %v", err)
	}
}

func TestLockChoices(t *testing.T) {
	var server time.Duration
	e := lockEnv(t, &server)
	ctx := context.Background()
	sid, info := e.start(store.SessionBrowser)
	if info.LockAfter != 0 || !info.LocksAt.IsZero() {
		t.Fatalf("the default is never: %+v", info)
	}
	e.now = e.now.Add(29 * 24 * time.Hour)
	if id, _ := e.native(sid, ""); id.Anonymous() {
		t.Fatal("locked with Never")
	}
	// The person's own choice, shorter than the server's.
	if err := e.st.SetLockAfter(ctx, e.member.ID, int64(time.Hour/time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, info := e.native(sid, ""); !info.Locked || info.LockAfter != time.Hour {
		t.Fatalf("the person's hour: %+v", info)
	}
	// The server's, when shorter, wins.
	server = 15 * time.Minute
	sid, info = e.start(store.SessionBrowser)
	if info.LockAfter != 15*time.Minute {
		t.Fatalf("the server's 15 minutes: %+v", info)
	}
	server = 8 * time.Hour
	if _, info := e.native(sid, ""); info.LockAfter != time.Hour {
		t.Fatalf("the person's hour under the server's 8: %+v", info)
	}
	for _, d := range []time.Duration{0, 15 * time.Minute, time.Hour, 8 * time.Hour, 24 * time.Hour, 7 * 24 * time.Hour} {
		if !ValidLock(d) {
			t.Errorf("%v refused", d)
		}
	}
	for _, d := range []time.Duration{time.Second, 14 * time.Minute, 30 * 24 * time.Hour, -time.Hour} {
		if ValidLock(d) {
			t.Errorf("%v accepted", d)
		}
	}
}

func TestInstalledSessionNeverLocksOrEnds(t *testing.T) {
	lock := 15 * time.Minute
	e := lockEnv(t, &lock)
	ctx := context.Background()
	if err := e.st.SetLockAfter(ctx, e.member.ID, int64(15*time.Minute/time.Second)); err != nil {
		t.Fatal(err)
	}
	sid, info := e.start(store.SessionInstalled)
	if info.LockAfter != 0 || !info.EndsAt.IsZero() || info.MaxAge != int(CookieLifetime/time.Second) {
		t.Fatalf("installed: %+v", info)
	}
	// Two years without any use, then three past the absolute limit.
	e.now = e.now.Add(2 * 365 * 24 * time.Hour)
	id, info := e.native(sid, "")
	if id.UserID() != e.member.ID || info.Locked || !info.Resend {
		t.Fatalf("after two years idle: %+v %+v", id, info)
	}
	e.now = e.now.Add(BrowserLifetime * 3)
	if id, _ := e.native(sid, "browser"); id.UserID() != e.member.ID {
		t.Fatal("past the absolute limit")
	}
	// A kind is never changed by what a later request says.
	if ss, _, _ := e.st.SessionByHash(ctx, HashSessionID(sid)); ss.Kind != store.SessionInstalled {
		t.Fatalf("kind %q", ss.Kind)
	}
	// It ends as every session does: a password change elsewhere.
	if err := e.svc.SetPassword(ctx, e.member.ID, "another-password", ""); err != nil {
		t.Fatal(err)
	}
	if id, _ := e.native(sid, ""); !id.Anonymous() {
		t.Fatal("survived a password change")
	}
}

func TestSharedComputerSession(t *testing.T) {
	var lock time.Duration // Never on the server: the shared computer still locks
	e := lockEnv(t, &lock)
	ctx := context.Background()
	sid, info := e.start(store.SessionShared)
	if info.LockAfter != SharedLockAfter || info.MaxAge != 0 || !info.EndsAt.Equal(e.now.Add(SharedLifetime)) {
		t.Fatalf("shared: %+v", info)
	}
	// Background requests keep its browser "there", not the lock away.
	for range 3 {
		e.now = e.now.Add(5 * time.Minute)
		e.native(sid, "")
	}
	if _, info := e.native(sid, ""); !info.Locked {
		t.Fatalf("not locked after 15 minutes: %+v", info)
	}
	// Its browser closed: nothing seen of it for SharedAway, it has ended.
	e.now = e.now.Add(SharedAway)
	if id, info := e.native(sid, ""); !id.Anonymous() || info.Hash != "" {
		t.Fatalf("still there after its browser went: %+v", info)
	}
	// A shared session in use ends at its absolute limit anyway.
	sid, info = e.start(store.SessionShared)
	for e.now.Before(info.EndsAt) {
		e.now = e.now.Add(10 * time.Minute)
		_, i := e.native(sid, "")
		if i.Hash == "" {
			break
		}
		if _, err := e.svc.Active(ctx, i); err != nil {
			t.Fatal(err)
		}
	}
	if id, _ := e.native(sid, ""); !id.Anonymous() {
		t.Fatal("past the shared computer's limit")
	}
}

func TestSessionOfBeforeTheUpgrade(t *testing.T) {
	lock := 15 * time.Minute
	e := lockEnv(t, &lock)
	ctx := context.Background()
	made := func() string {
		id, hash := NewSessionID()
		if err := e.st.CreateSession(ctx, store.Session{IDHash: hash, UserID: e.member.ID, CreatedAt: e.now.Add(-400 * 24 * time.Hour).Unix(),
			LastSeenAt: e.now.Add(-time.Hour).Unix(), ExpiresAt: e.now.Add(29 * 24 * time.Hour).Unix()}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	// The app on a phone's Home Screen opens: it says so, and its session
	// becomes the installed app's, unlocked although it was last seen an
	// hour ago.
	phone := made()
	if id, info := e.native(phone, "standalone"); id.Anonymous() || info.Kind != store.SessionInstalled || !info.Resend {
		t.Fatalf("the phone: %+v %+v", id, info)
	}
	// A browser tab: an ordinary session from now, with a fresh limit.
	tab := made()
	_, info := e.native(tab, "browser")
	if info.Kind != store.SessionBrowser || info.Locked || !info.EndsAt.Equal(e.now.Add(BrowserLifetime)) {
		t.Fatalf("the tab: %+v", info)
	}
	// Without the header (a script with a copied cookie), nothing changes:
	// it keeps its end, no longer slides, and locks as a browser tab does.
	old := made()
	_, info = e.native(old, "")
	if info.Kind != "" || !info.Locked {
		t.Fatalf("an old session used without the app: %+v", info)
	}
	ss, _, _ := e.st.SessionByHash(ctx, HashSessionID(old))
	if ss.ExpiresAt != e.now.Add(29*24*time.Hour).Unix() {
		t.Fatalf("its end moved: %+v", ss)
	}
}
