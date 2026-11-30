// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"
)

// SEC2 (migration 0020): a device lives and dies with the session that set
// it up, and a session knows its kind and its last use.

func (f inboxFixture) session(t *testing.T, u User, name, kind string) string {
	t.Helper()
	hash := "hash-" + name
	if err := f.s.CreateSession(context.Background(), Session{IDHash: hash, UserID: u.ID, CreatedAt: 10, LastSeenAt: 10,
		ExpiresAt: 1000, Kind: kind, LastActiveAt: 10}); err != nil {
		t.Fatal(err)
	}
	return hash
}

func (f inboxFixture) sessionDevice(t *testing.T, u User, endpoint, session string) *Device {
	t.Helper()
	d := &Device{WorkspaceID: f.ws, UserID: u.ID, Label: "on " + endpoint, Platform: "macOS", Origin: "https://notify.example.com",
		Endpoint: endpoint, P256dh: "p-" + endpoint, Auth: "a-" + endpoint, CreatedAt: 10, LastSeenAt: 10, SessionHash: session}
	if _, err := f.s.RegisterDevice(context.Background(), d, 20); err != nil {
		t.Fatal(err)
	}
	return d
}

func (f inboxFixture) deviceIDs(t *testing.T, u User) string {
	t.Helper()
	list, err := f.s.ListDevices(context.Background(), f.ws, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	out := ""
	for _, d := range list {
		out += d.Endpoint + " "
	}
	return out
}

func TestSessionEndsItsDevices(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name string
		end  func(f inboxFixture) error
		left string // the devices left, newest first
	}{
		{"sign out", func(f inboxFixture) error { return f.s.DeleteSession(ctx, "hash-laptop") }, "legacy phone "},
		{"sign out everywhere", func(f inboxFixture) error { return f.s.DeleteUserSessions(ctx, f.u.ID, "") }, ""},
		// A password change keeps the session it was made in, and its device.
		{"password change", func(f inboxFixture) error { return f.s.DeleteUserSessions(ctx, f.u.ID, "hash-phone") }, "phone "},
		{"disabled", func(f inboxFixture) error {
			at := int64(99)
			_, err := f.s.UpdateUser(ctx, f.ws, f.u.ID, UserChange{DisabledAt: &at})
			return err
		}, ""},
		{"expired", func(f inboxFixture) error { _, err := f.s.DeleteExpiredSessions(ctx, 2000); return err }, "legacy "},
		{"deleted", func(f inboxFixture) error { return f.s.DeleteUser(ctx, f.ws, f.u.ID) }, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newInboxFixture(t)
			// An admin, so that deleting and disabling ann is allowed.
			newUser(t, f.s, f.ws, "boss", RoleAdmin)
			f.session(t, f.u, "laptop", SessionBrowser)
			f.session(t, f.u, "phone", SessionInstalled)
			f.sessionDevice(t, f.u, "laptop", "hash-laptop")
			f.sessionDevice(t, f.u, "phone", "hash-phone")
			f.device(t, f.u, "legacy") // registered before 1.0.0-test.12: no session
			if err := c.end(f); err != nil {
				t.Fatal(err)
			}
			if got := f.deviceIDs(t, f.u); got != c.left {
				t.Errorf("devices left %q, want %q", got, c.left)
			}
			var orphans int
			if err := f.s.reader.QueryRow(`SELECT count(*) FROM device_sessions ds LEFT JOIN devices d ON d.id = ds.device_id
				LEFT JOIN sessions s ON s.id_hash = ds.session_hash WHERE d.id IS NULL OR s.id_hash IS NULL`).Scan(&orphans); err != nil || orphans != 0 {
				t.Errorf("device_sessions rows without a device or a session: %d, %v", orphans, err)
			}
		})
	}
}

func TestSessionStateAndRotation(t *testing.T) {
	ctx := context.Background()
	f := newInboxFixture(t)
	hash := f.session(t, f.u, "tab", SessionBrowser)
	d := f.sessionDevice(t, f.u, "tab", hash)
	if d.SessionHash != hash || d.SessionEndsAt != 1000 {
		t.Fatalf("registered: %q %d", d.SessionHash, d.SessionEndsAt)
	}
	ss, _, err := f.s.SessionByHash(ctx, hash)
	if err != nil || ss.Kind != SessionBrowser || ss.LastActiveAt != 10 {
		t.Fatalf("session %+v %v", ss, err)
	}
	if err := f.s.SessionSeen(ctx, hash, 40); err != nil {
		t.Fatal(err)
	}
	if ss, _, _ = f.s.SessionByHash(ctx, hash); ss.LastSeenAt != 40 || ss.LastActiveAt != 10 {
		t.Fatalf("seen is not use: %+v", ss)
	}
	if err := f.s.SessionActive(ctx, hash, 50); err != nil {
		t.Fatal(err)
	}
	if ss, _, _ = f.s.SessionByHash(ctx, hash); ss.LastActiveAt != 50 || ss.LastSeenAt != 50 {
		t.Fatalf("after use: %+v", ss)
	}
	// A new id: the state and the device follow; the old id is gone.
	if err := f.s.RotateSession(ctx, hash, "hash-new", 60); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.s.SessionByHash(ctx, hash); !errors.Is(err, ErrNotFound) {
		t.Fatalf("old id: %v", err)
	}
	if ss, _, _ = f.s.SessionByHash(ctx, "hash-new"); ss.Kind != SessionBrowser || ss.LastActiveAt != 60 {
		t.Fatalf("rotated: %+v", ss)
	}
	if got, _ := f.s.DeviceByID(ctx, f.ws, f.u.ID, d.ID); got.SessionHash != "hash-new" {
		t.Fatalf("device after rotation: %q", got.SessionHash)
	}
	if err := f.s.RotateSession(ctx, hash, "hash-other", 70); !errors.Is(err, ErrNotFound) {
		t.Fatalf("rotating a gone session: %v", err)
	}
	// The same browser registering again from another session moves the device.
	other := f.session(t, f.u, "again", SessionBrowser)
	again := f.sessionDevice(t, f.u, "tab", other)
	if again.ID != d.ID || again.SessionHash != other {
		t.Fatalf("registered again: %+v", again)
	}
	if err := f.s.DeleteSession(ctx, "hash-new"); err != nil {
		t.Fatal(err)
	}
	if got := f.deviceIDs(t, f.u); got != "tab " {
		t.Fatalf("the device went with its old session: %q", got)
	}
	views, err := f.s.ListSessions(ctx, f.u.ID)
	if err != nil || len(views) != 1 || views[0].IDHash != other || fmt.Sprint(views[0].Devices) != "[on tab]" {
		t.Fatalf("sessions %+v %v", views, err)
	}
}

func TestClassifySessionOnce(t *testing.T) {
	ctx := context.Background()
	f := newInboxFixture(t)
	old := f.session(t, f.u, "old", "") // made before 1.0.0-test.12
	ss, _, _ := f.s.SessionByHash(ctx, old)
	if ss.Kind != "" || ss.LastActiveAt != 10 {
		t.Fatalf("legacy %+v", ss)
	}
	if ok, err := f.s.ClassifySession(ctx, old, SessionInstalled, 20, 5000); err != nil || !ok {
		t.Fatalf("classify: %v %v", ok, err)
	}
	if ok, err := f.s.ClassifySession(ctx, old, SessionBrowser, 30, 40); err != nil || ok {
		t.Fatalf("classified twice: %v %v", ok, err)
	}
	if ss, _, _ = f.s.SessionByHash(ctx, old); ss.Kind != SessionInstalled || ss.ExpiresAt != 5000 || ss.LastActiveAt != 20 {
		t.Fatalf("classified %+v", ss)
	}
	if ok, err := f.s.ClassifySession(ctx, "nobody", SessionBrowser, 30, 40); err != nil || ok {
		t.Fatalf("an unknown session: %v %v", ok, err)
	}
}

func TestLockAfterPreference(t *testing.T) {
	ctx := context.Background()
	f := newInboxFixture(t)
	if f.u.LockAfter != 0 {
		t.Fatalf("default %d", f.u.LockAfter)
	}
	if err := f.s.SetLockAfter(ctx, f.u.ID, 900); err != nil {
		t.Fatal(err)
	}
	if u, _ := f.s.UserByID(ctx, f.ws, f.u.ID); u.LockAfter != 900 {
		t.Fatalf("stored %d", u.LockAfter)
	}
	hash := f.session(t, f.u, "s", SessionBrowser)
	if _, u, _ := f.s.SessionByHash(ctx, hash); u.LockAfter != 900 {
		t.Fatalf("with the session %d", u.LockAfter)
	}
	if err := f.s.SetLockAfter(ctx, f.u.ID, 0); err != nil {
		t.Fatal(err)
	}
	if u, _ := f.s.UserByID(ctx, f.ws, f.u.ID); u.LockAfter != 0 {
		t.Fatalf("cleared %d", u.LockAfter)
	}
}

// Fill and check for migration 0020 (sqlite_upgrade_test.go): fill 2's
// session becomes an installed app's, bob signs in on a laptop that gets
// a device of its own, and ann chose a lock of an hour. Fill 4's device
// stays without a session.
func fillSessionState(t *testing.T, db *sql.DB, d *upgradeData) {
	execAll(t, db,
		fmt.Sprintf(`INSERT INTO session_state (id_hash, kind, last_active_at) VALUES ('%s', 'installed', %d)`, hashToken("upgrade-session"), d.now),
		fmt.Sprintf(`INSERT INTO sessions (id_hash, user_id, created_at, last_seen_at, expires_at) VALUES ('%s', %d, %d, %d, %d)`,
			hashToken("bob-session"), d.bob, d.now, d.now, d.exp),
		fmt.Sprintf(`INSERT INTO session_state (id_hash, kind, last_active_at) VALUES ('%s', 'browser', %d)`, hashToken("bob-session"), d.now),
		fmt.Sprintf(`INSERT INTO devices (workspace_id, user_id, label, platform, origin, push_endpoint, push_p256dh, push_auth, state, created_at, last_seen_at)
			VALUES (%d, %d, 'Bob''s laptop', 'macOS', 'https://notify.example.com', 'https://push.example.invalid/bob-1', 'fake-p256dh', 'fake-auth', 'receiving', %d, %d)`,
			d.ws, d.bob, d.now, d.now))
	if err := db.QueryRow(`SELECT id FROM devices WHERE push_endpoint = 'https://push.example.invalid/bob-1'`).Scan(&d.laptop); err != nil {
		t.Fatal(err)
	}
	execAll(t, db,
		fmt.Sprintf(`INSERT INTO device_sessions (device_id, session_hash) VALUES (%d, '%s')`, d.laptop, hashToken("bob-session")),
		fmt.Sprintf(`INSERT INTO sign_in_prefs (user_id, lock_after) VALUES (%d, 3600)`, d.ann))
}

func checkSessionState(t *testing.T, s *SQLite, d *upgradeData) {
	ctx := context.Background()
	ss, u, err := s.SessionByHash(ctx, hashToken("upgrade-session"))
	if err != nil || ss.Kind != SessionInstalled || ss.LastActiveAt != d.now || u.LockAfter != 3600 {
		t.Errorf("ann's session: %+v, lock %d, %v", ss, u.LockAfter, err)
	}
	if ss, _, err := s.SessionByHash(ctx, hashToken("bob-session")); err != nil || ss.Kind != SessionBrowser {
		t.Errorf("bob's session: %+v %v", ss, err)
	}
	if dev, err := s.DeviceByID(ctx, d.ws, d.bob, d.laptop); err != nil || dev.SessionHash != hashToken("bob-session") || dev.SessionEndsAt != d.exp {
		t.Errorf("bob's laptop: %+v %v", dev, err)
	}
	if dev, err := s.DeviceByID(ctx, d.ws, d.ann, d.device); err != nil || dev.SessionHash != "" {
		t.Errorf("ann's phone of before: %+v %v", dev, err)
	}
}
