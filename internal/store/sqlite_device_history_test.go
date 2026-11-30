// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
)

// SEC3 A2 (migration 0028): a device keeps its history across sign-out and
// sign-in; SEC3 DEV3 (0029): the push key pair can be replaced.

// signedIn registers the same browser (endpoint and keys) for u from a new
// session, as signing in again does.
func (f inboxFixture) signedIn(t *testing.T, u User, endpoint, session string, at int64) *Device {
	t.Helper()
	if err := f.s.CreateSession(context.Background(), Session{IDHash: session, UserID: u.ID, CreatedAt: at, LastSeenAt: at,
		ExpiresAt: at + 10_000, Kind: SessionBrowser, LastActiveAt: at}); err != nil {
		t.Fatal(err)
	}
	d := &Device{WorkspaceID: f.ws, UserID: u.ID, Label: "Chrome on macOS", Platform: "macOS", Origin: "https://notify.example.com",
		Endpoint: endpoint, P256dh: "p-" + endpoint, Auth: "a-" + endpoint, CreatedAt: at, LastSeenAt: at, SessionHash: session}
	if _, err := f.s.RegisterDevice(context.Background(), d, 20); err != nil {
		t.Fatal(err)
	}
	return d
}

// confirm sends the device a delivery and confirms it with build.
func (f inboxFixture) confirm(t *testing.T, d *Device, receipt string, at int64, build string) {
	t.Helper()
	ctx := context.Background()
	l := &Delivery{DeviceID: d.ID, Status: DeliveryQueued, ReceiptHash: receipt, CreatedAt: at}
	if err := f.s.CreateDeliveries(ctx, []*Delivery{l}); err != nil {
		t.Fatal(err)
	}
	l.Attempts = 1
	if err := f.s.DeliverySent(ctx, l, at); err != nil {
		t.Fatal(err)
	}
	if uid, err := f.s.ReceiveDelivery(ctx, receipt, at+1, build); err != nil || uid != d.UserID {
		t.Fatalf("receipt: %d %v", uid, err)
	}
}

func kinds(es []DeviceEvent) string {
	out := ""
	for _, e := range es {
		out += e.Kind + ":" + e.Detail + " "
	}
	return out
}

func TestDeviceKeepsItsHistoryAcrossSignIns(t *testing.T) {
	f := newInboxFixture(t)
	ctx := context.Background()
	ep := "https://fcm.googleapis.com/fcm/send/mac"
	d := f.signedIn(t, f.u, ep, "s1", 100)
	if d.HistoryID == 0 || d.State != DeviceWaiting {
		t.Fatalf("new device: %+v", d)
	}
	f.confirm(t, d, "r1", 200, "b1")
	if _, err := f.s.RenameDevice(ctx, f.ws, f.u.ID, d.ID, "Ann's Mac"); err != nil {
		t.Fatal(err)
	}
	// A later push that was not confirmed (a laptop asleep) leaves it receiving.
	l := &Delivery{DeviceID: d.ID, Status: DeliveryQueued, ReceiptHash: "r2", CreatedAt: 300}
	_ = f.s.CreateDeliveries(ctx, []*Delivery{l})
	l.Attempts = 1
	_ = f.s.DeliverySent(ctx, l, 300)
	if got, _ := f.s.DeviceByID(ctx, f.ws, f.u.ID, d.ID); got.State != DeviceReceiving || got.Attention(400) != "" {
		t.Fatalf("after an unconfirmed push: %s, attention %q", got.State, got.Attention(400))
	}

	// Sign out: the session goes, and the device row with it (DEV1).
	if err := f.s.DeleteSession(ctx, "s1"); err != nil {
		t.Fatal(err)
	}
	if list, _ := f.s.ListDevices(ctx, f.ws, f.u.ID); len(list) != 0 {
		t.Fatalf("a device outlived its session: %+v", list)
	}

	// Sign in again: the same browser, the same device as far as anyone can tell.
	back := f.signedIn(t, f.u, ep, "s2", 500)
	got, err := f.s.DeviceByID(ctx, f.ws, f.u.ID, back.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Label != "Ann's Mac" || !got.Renamed || got.State != DeviceReceiving || got.LastReceivedAt != 201 || got.LastSentAt != 300 ||
		got.WorkerBuild != "b1" || got.ConfirmedBuild != "b1" || got.CreatedAt != 100 || got.SessionHash != "s2" || got.HistoryID != d.HistoryID {
		t.Fatalf("back after signing in again: %+v", got)
	}
	if a := got.Attention(600); a != "" {
		t.Fatalf("a new sign-in asks for a test: %q", a)
	}
	hs, err := f.s.DeviceHistories(ctx, []int64{got.ID})
	if err != nil {
		t.Fatal(err)
	}
	if k := kinds(hs[got.ID]); k != "returned: confirmed:b1 " {
		t.Fatalf("history: %q", k)
	}

	// Someone else signs in on the same browser and turns notifications on
	// with its subscription: a device of theirs, with nothing of ann's.
	_ = f.s.DeleteSession(ctx, "s2")
	bob := newUser(t, f.s, f.ws, "bob", RoleMember)
	theirs := f.signedIn(t, bob, ep, "s3", 700)
	tg, _ := f.s.DeviceByID(ctx, f.ws, bob.ID, theirs.ID)
	if tg.Label != "Chrome on macOS" || tg.State != DeviceWaiting || tg.LastReceivedAt != 0 || tg.WorkerBuild != "" || tg.HistoryID == d.HistoryID {
		t.Fatalf("bob got ann's history: %+v", tg)
	}
	if hs, _ := f.s.DeviceHistories(ctx, []int64{theirs.ID}); len(hs[theirs.ID]) != 0 {
		t.Fatalf("bob's history: %q", kinds(hs[theirs.ID]))
	}
	// Ann, back on it after bob signed out, gets hers back.
	_ = f.s.DeleteSession(ctx, "s3")
	again := f.signedIn(t, f.u, ep, "s4", 900)
	if g, _ := f.s.DeviceByID(ctx, f.ws, f.u.ID, again.ID); g.Label != "Ann's Mac" || g.LastReceivedAt != 201 {
		t.Fatalf("ann after bob: %+v", g)
	}
}

func TestDeviceHistoryNeedsTheSameSubscription(t *testing.T) {
	f := newInboxFixture(t)
	ctx := context.Background()
	ep := "https://fcm.googleapis.com/fcm/send/known"
	d := f.signedIn(t, f.u, ep, "s1", 100)
	f.confirm(t, d, "r1", 200, "b1")
	_ = f.s.DeleteSession(ctx, "s1")

	// The endpoint with other keys is not that browser: a new device.
	_ = f.s.CreateSession(ctx, Session{IDHash: "s2", UserID: f.u.ID, ExpiresAt: 10_000, Kind: SessionBrowser})
	other := &Device{WorkspaceID: f.ws, UserID: f.u.ID, Origin: "o", Endpoint: ep, P256dh: "forged", Auth: "forged", CreatedAt: 300, LastSeenAt: 300, SessionHash: "s2"}
	if _, err := f.s.RegisterDevice(ctx, other, 20); err != nil {
		t.Fatal(err)
	}
	if g, _ := f.s.DeviceByID(ctx, f.ws, f.u.ID, other.ID); g.LastReceivedAt != 0 || g.State != DeviceWaiting {
		t.Fatalf("other keys got the history: %+v", g)
	}

	// Another person cannot take over a live device with its endpoint alone.
	bob := newUser(t, f.s, f.ws, "bob", RoleMember)
	steal := &Device{WorkspaceID: f.ws, UserID: bob.ID, Origin: "o", Endpoint: ep, P256dh: "p-x", Auth: "a-x", CreatedAt: 400, LastSeenAt: 400}
	if _, err := f.s.RegisterDevice(ctx, steal, 20); !errors.Is(err, ErrConflict) {
		t.Fatalf("an endpoint with other keys moved to another person: %v", err)
	}
	if list, _ := f.s.ListDevices(ctx, f.ws, f.u.ID); len(list) != 1 {
		t.Fatalf("ann's device went: %+v", list)
	}
}

func TestDeviceAttention(t *testing.T) {
	f := newInboxFixture(t)
	ctx := context.Background()
	d := f.signedIn(t, f.u, "e1", "s1", 100)
	if g, _ := f.s.DeviceByID(ctx, f.ws, f.u.ID, d.ID); g.Attention(200) != "" {
		t.Fatal("a device never confirmed asks for a test: it is waiting, which says so")
	}
	f.confirm(t, d, "r1", 200, "b1")
	g, _ := f.s.DeviceByID(ctx, f.ws, f.u.ID, d.ID)
	if a := g.Attention(201 + StaleAfter); a != "" {
		t.Fatalf("30 days to the second: %q", a)
	}
	if a := g.Attention(202 + StaleAfter); a != AttentionStale {
		t.Fatalf("after 30 days: %q", a)
	}

	// Skirl's code on it changed (it said so when registering): ask.
	_ = f.s.CreateSession(ctx, Session{IDHash: "s2", UserID: f.u.ID, ExpiresAt: 10_000, Kind: SessionBrowser})
	re := &Device{WorkspaceID: f.ws, UserID: f.u.ID, Origin: "o", Endpoint: "e1", P256dh: "p-e1", Auth: "a-e1", LastSeenAt: 300,
		SessionHash: "s2", ReportedBuild: "b2"}
	if _, err := f.s.RegisterDevice(ctx, re, 20); err != nil {
		t.Fatal(err)
	}
	if g, _ = f.s.DeviceByID(ctx, f.ws, f.u.ID, d.ID); g.Attention(400) != AttentionBuild {
		t.Fatalf("a new build: %q (%+v)", g.Attention(400), g)
	}
	// The next notification it confirms, from that build, settles it.
	f.confirm(t, d, "r2", 500, "b2")
	if g, _ = f.s.DeviceByID(ctx, f.ws, f.u.ID, d.ID); g.Attention(600) != "" || g.ConfirmedBuild != "b2" {
		t.Fatalf("after confirming with the new build: %q %+v", g.Attention(600), g)
	}

	// A failure since its last confirmation: ask, until the next one.
	if err := f.s.DeviceFailed(ctx, d.ID, 700, "push service refused: 403"); err != nil {
		t.Fatal(err)
	}
	if g, _ = f.s.DeviceByID(ctx, f.ws, f.u.ID, d.ID); g.Attention(800) != AttentionFailed || g.FailedReason != "push service refused: 403" {
		t.Fatalf("after a failure: %q %+v", g.Attention(800), g)
	}
	f.confirm(t, d, "r3", 900, "b2")
	if g, _ = f.s.DeviceByID(ctx, f.ws, f.u.ID, d.ID); g.Attention(1000) != "" {
		t.Fatalf("after confirming again: %q", g.Attention(1000))
	}
	hs, _ := f.s.DeviceHistories(ctx, []int64{d.ID})
	if k := kinds(hs[d.ID]); k != "confirmed:b2 failed:push service refused: 403 build:b2 " {
		t.Fatalf("history: %q", k)
	}
}

func TestDeviceHistoryKeepsAFewOfEachKind(t *testing.T) {
	f := newInboxFixture(t)
	ctx := context.Background()
	d := f.signedIn(t, f.u, "e1", "s1", 100)
	for i := range 8 {
		f.confirm(t, d, fmt.Sprintf("r%d", i), int64(10_000*(i+1)), fmt.Sprintf("b%d", i))
	}
	hs, _ := f.s.DeviceHistories(ctx, []int64{d.ID})
	n := map[string]int{}
	for _, e := range hs[d.ID] {
		n[e.Kind]++
	}
	if n[EventConfirmed] != EventsKept || n[EventBuild] != EventsKept {
		t.Fatalf("kept %v", n)
	}
	// Confirmations within the hour are one line, moved to the newest.
	f.confirm(t, d, "q1", 100_000, "b7")
	f.confirm(t, d, "q2", 100_600, "b7")
	hs, _ = f.s.DeviceHistories(ctx, []int64{d.ID})
	if e := hs[d.ID][0]; e.Kind != EventConfirmed || e.At != 100_601 || hs[d.ID][1].At == 100_001 {
		t.Fatalf("newest lines: %+v", hs[d.ID][:2])
	}
}

func TestRemovedDeviceForgetsItsHistory(t *testing.T) {
	f := newInboxFixture(t)
	ctx := context.Background()
	d := f.signedIn(t, f.u, "e1", "s1", 100)
	f.confirm(t, d, "r1", 200, "b1")
	if err := f.s.DeleteDevice(ctx, f.ws, f.u.ID, d.ID); err != nil {
		t.Fatal(err)
	}
	again := f.signedIn(t, f.u, "e1", "s2", 300)
	if g, _ := f.s.DeviceByID(ctx, f.ws, f.u.ID, again.ID); g.LastReceivedAt != 0 || g.State != DeviceWaiting {
		t.Fatalf("a removed device came back with its history: %+v", g)
	}
}

func TestNewSubscriptionKeepsTheDevice(t *testing.T) {
	f := newInboxFixture(t)
	ctx := context.Background()
	d := f.signedIn(t, f.u, "old", "s1", 100)
	f.confirm(t, d, "r1", 200, "b1")

	// The page makes a new subscription (a new push key) and names the old one.
	n := &Device{WorkspaceID: f.ws, UserID: f.u.ID, Label: "Chrome on macOS", Origin: "o", Endpoint: "new", P256dh: "p-new", Auth: "a-new",
		LastSeenAt: 300, SessionHash: "s1", PreviousEndpoint: "old", VAPIDKey: "K2"}
	if _, err := f.s.RegisterDevice(ctx, n, 20); err != nil {
		t.Fatal(err)
	}
	g, _ := f.s.DeviceByID(ctx, f.ws, f.u.ID, d.ID)
	if n.ID != d.ID || g.Endpoint != "new" || g.LastReceivedAt != 201 || g.VAPIDKey != "K2" {
		t.Fatalf("after a new subscription: %d (was %d) %+v", n.ID, d.ID, g)
	}

	// Signed out, then the browser's next sign-in comes with yet another one.
	_ = f.s.DeleteSession(ctx, "s1")
	back := f.signedIn(t, f.u, "newer", "s2", 400)
	if g, _ := f.s.DeviceByID(ctx, f.ws, f.u.ID, back.ID); g.LastReceivedAt != 0 {
		t.Fatalf("an unrelated subscription got the history: %+v", g)
	}
	_ = f.s.DeleteDevice(ctx, f.ws, f.u.ID, back.ID)
	_ = f.s.CreateSession(ctx, Session{IDHash: "s3", UserID: f.u.ID, ExpiresAt: 10_000, Kind: SessionBrowser})
	named := &Device{WorkspaceID: f.ws, UserID: f.u.ID, Origin: "o", Endpoint: "newest", P256dh: "p", Auth: "a", LastSeenAt: 500,
		SessionHash: "s3", PreviousEndpoint: "new"}
	if _, err := f.s.RegisterDevice(ctx, named, 20); err != nil {
		t.Fatal(err)
	}
	if g, _ := f.s.DeviceByID(ctx, f.ws, f.u.ID, named.ID); g.LastReceivedAt != 201 {
		t.Fatalf("the history did not follow the named subscription: %+v", g)
	}

	// Another person cannot name someone else's subscription as theirs.
	bob := newUser(t, f.s, f.ws, "bob", RoleMember)
	bobs := &Device{WorkspaceID: f.ws, UserID: bob.ID, Origin: "o", Endpoint: "bob-1", P256dh: "p", Auth: "a", LastSeenAt: 600, PreviousEndpoint: "newest"}
	if _, err := f.s.RegisterDevice(ctx, bobs, 20); err != nil {
		t.Fatal(err)
	}
	if g, _ := f.s.DeviceByID(ctx, f.ws, bob.ID, bobs.ID); g.LastReceivedAt != 0 || g.ID == named.ID {
		t.Fatalf("bob took ann's device: %+v", g)
	}
	if g, err := f.s.DeviceByID(ctx, f.ws, f.u.ID, named.ID); err != nil || g.Endpoint != "newest" {
		t.Fatalf("ann's device after bob: %+v %v", g, err)
	}
}

func TestRotatePushKeys(t *testing.T) {
	f := newInboxFixture(t)
	ctx := context.Background()
	if err := f.s.EnsureSettings(ctx, f.ws, map[string]string{SettingPushPrivate: "priv1", SettingPushPublic: "K1"}); err != nil {
		t.Fatal(err)
	}
	d := f.signedIn(t, f.u, "e1", "s1", 100) // made with K1, before any key was recorded
	if n, err := f.s.RotatePushKeys(ctx, f.ws, "priv2", "K2", "gone", 200); err != nil || n != 0 {
		t.Fatalf("rotate: %d %v", n, err)
	}
	rows, _ := f.s.Settings(ctx, f.ws, "push.vapid_")
	if rows[SettingPushPublic] != "K2" || rows[SettingPushPrivate] != "priv2" || rows[SettingPushPreviousPublic] != "K1" || rows[SettingPushPreviousPrivate] != "priv1" {
		t.Fatalf("settings after rotating: %v", rows)
	}
	if g, _ := f.s.DeviceByID(ctx, f.ws, f.u.ID, d.ID); g.VAPIDKey != "K1" {
		t.Fatalf("device's key: %q", g.VAPIDKey)
	}
	if ok, err := f.s.RetirePushKey(ctx, f.ws); err != nil || ok {
		t.Fatalf("retired while a device uses it: %v %v", ok, err)
	}
	if n, _ := f.s.DevicesOnKey(ctx, f.ws, "K1"); n != 1 {
		t.Fatalf("on K1: %d", n)
	}
	// The device moves; the old pair goes from the database.
	if err := f.s.MoveDevice(ctx, d.ID, "e2", "p2", "a2", "K2", 300); err != nil {
		t.Fatal(err)
	}
	if ok, err := f.s.RetirePushKey(ctx, f.ws); err != nil || !ok {
		t.Fatalf("not retired: %v %v", ok, err)
	}
	rows, _ = f.s.Settings(ctx, f.ws, "push.vapid_")
	if _, ok := rows[SettingPushPreviousPrivate]; ok {
		t.Fatalf("the old private key is still stored: %v", rows)
	}
	g, _ := f.s.DeviceByID(ctx, f.ws, f.u.ID, d.ID)
	hs, _ := f.s.DeviceHistories(ctx, []int64{d.ID})
	if g.Endpoint != "e2" || g.VAPIDKey != "K2" || kinds(hs[d.ID]) != "new_subscription:new push key " {
		t.Fatalf("moved: %+v %q", g, kinds(hs[d.ID]))
	}

	// Two replacements while a device is still on the first: it is failing.
	other := f.signedIn(t, f.u, "e3", "s2", 400)
	_, _ = f.s.RotatePushKeys(ctx, f.ws, "priv3", "K3", "made with a push key this server no longer has", 500)
	if n, err := f.s.RotatePushKeys(ctx, f.ws, "priv4", "K4", "made with a push key this server no longer has", 600); err != nil || n != 2 {
		t.Fatalf("second rotation: %d %v", n, err)
	}
	if g, _ := f.s.DeviceByID(ctx, f.ws, f.u.ID, other.ID); g.State != DeviceFailing {
		t.Fatalf("a device on a key that is gone: %+v", g)
	}
}

// TestUpgradeFromTest12KeepsDeviceHistory is the owner's case: a server at
// 1.0.0-test.12's schema (25) with a Mac that confirmed notifications, then
// was sent one it has not confirmed yet (asleep: test.12 left it
// "waiting"). After the upgrade it reads receiving and asks for nothing;
// signing out and in again gives it back its history, and nothing asks for
// a test.
func TestUpgradeFromTest12KeepsDeviceHistory(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "skirl.db")
	d := buildAtSchema(t, path, 25)
	db := rawOpen(t, path)
	execAll(t, db,
		fmt.Sprintf(`UPDATE devices SET label = 'Sam''s Mac', state = 'waiting', last_sent_at = %d, last_received_at = %d WHERE id = %d`,
			d.now, d.now-60, d.laptop),
		fmt.Sprintf(`INSERT INTO device_workers (device_id, worker_build, worker_seen_at) VALUES (%d, 'test12build', %d)`, d.laptop, d.now-60))
	_ = db.Close()

	s, err := OpenSQLite(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	mac, err := s.DeviceByID(ctx, d.ws, d.bob, d.laptop)
	if err != nil {
		t.Fatal(err)
	}
	if mac.State != DeviceReceiving || mac.Attention(d.now) != "" || mac.HistoryID == 0 || mac.ConfirmedBuild != "test12build" {
		t.Fatalf("the Mac after the upgrade: %+v, attention %q", mac, mac.Attention(d.now))
	}
	if err := s.DeleteSession(ctx, hashToken("bob-session")); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.ListDevices(ctx, d.ws, d.bob); len(list) != 0 {
		t.Fatalf("the Mac outlived its session: %+v", list)
	}
	if err := s.CreateSession(ctx, Session{IDHash: "bob-again", UserID: d.bob, CreatedAt: d.now, LastSeenAt: d.now, ExpiresAt: d.exp,
		Kind: SessionBrowser, LastActiveAt: d.now}); err != nil {
		t.Fatal(err)
	}
	again := &Device{WorkspaceID: d.ws, UserID: d.bob, Label: "Chrome on macOS", Platform: "macOS", Origin: "https://notify.example.com",
		Endpoint: mac.Endpoint, P256dh: mac.P256dh, Auth: mac.Auth, CreatedAt: d.now + 10, LastSeenAt: d.now + 10, SessionHash: "bob-again"}
	if _, err := s.RegisterDevice(ctx, again, 20); err != nil {
		t.Fatal(err)
	}
	back, _ := s.DeviceByID(ctx, d.ws, d.bob, again.ID)
	// "Sam's Mac" is not a name the app gives: the person chose it, and
	// it stays through registrations to come.
	if back.State != DeviceReceiving || back.LastReceivedAt != d.now-60 || back.WorkerBuild != "test12build" || back.Label != "Sam's Mac" ||
		!back.Renamed || back.Attention(d.now+20) != "" {
		t.Fatalf("the Mac signed in again: %+v, attention %q", back, back.Attention(d.now+20))
	}
}

// Upgrade fills and checks (sqlite_upgrade_test.go).

// fillDeviceHistory: at schema 28, a device of bob's that came back after a
// sign-out, with its history.
func fillDeviceHistory(t *testing.T, db *sql.DB, d *upgradeData) {
	var dev, h int64
	execAll(t, db,
		fmt.Sprintf(`INSERT INTO devices (workspace_id, user_id, label, platform, origin, push_endpoint, push_p256dh, push_auth, state, created_at, last_seen_at, last_received_at)
			VALUES (%d, %d, 'Bob''s Mac', 'macOS', 'https://notify.example.com', 'https://push.example.invalid/bob-mac', 'fake-p256dh', 'fake-auth', 'receiving', %d, %d, %d)`,
			d.ws, d.bob, d.now, d.now, d.now),
		fmt.Sprintf(`INSERT INTO device_histories (user_id, endpoint_hash, keys_hash, label, renamed, created_at, last_received_at, confirmed_build)
			VALUES (%d, '%s', '%s', 'Bob''s Mac', 1, %d, %d, 'build-28')`, d.bob, DeviceHash("https://push.example.invalid/bob-mac"),
			keysHash("fake-p256dh", "fake-auth"), d.now, d.now))
	_ = db.QueryRow(`SELECT id FROM devices WHERE push_endpoint = 'https://push.example.invalid/bob-mac'`).Scan(&dev)
	_ = db.QueryRow(`SELECT id FROM device_histories WHERE label = 'Bob''s Mac'`).Scan(&h)
	execAll(t, db,
		fmt.Sprintf(`INSERT INTO device_links (device_id, history_id) VALUES (%d, %d)`, dev, h),
		fmt.Sprintf(`INSERT INTO device_events (history_id, at, kind, detail) VALUES (%d, %d, 'returned', '')`, h, d.now))
}

func checkDeviceHistory(t *testing.T, s *SQLite, d *upgradeData) {
	ctx := context.Background()
	// The devices of before have a history now, and keep their state.
	for _, c := range []struct {
		user, id int64
		name     string
	}{{d.ann, d.device, "ann's phone"}, {d.bob, d.laptop, "bob's laptop"}} {
		if c.id == 0 {
			continue // built below the schema that made it
		}
		dev, err := s.DeviceByID(ctx, d.ws, c.user, c.id)
		if err != nil || dev.HistoryID == 0 || dev.State != DeviceReceiving || dev.Attention(d.now) != "" {
			t.Errorf("%s after the upgrade: %+v %v", c.name, dev, err)
		}
	}
	list, err := s.ListDevices(ctx, d.ws, d.bob)
	if err != nil {
		t.Fatal(err)
	}
	for _, dev := range list {
		if dev.Endpoint != "https://push.example.invalid/bob-mac" {
			continue
		}
		hs, _ := s.DeviceHistories(ctx, []int64{dev.ID})
		if !dev.Renamed || dev.ConfirmedBuild != "build-28" || kinds(hs[dev.ID]) != "returned: " {
			t.Errorf("bob's Mac: %+v %q", dev, kinds(hs[dev.ID]))
		}
		return
	}
	t.Errorf("bob's Mac is gone: %+v", list)
}

// fillPushKeys: at schema 29, ann's phone was made with a key replaced since.
func fillPushKeys(t *testing.T, db *sql.DB, d *upgradeData) {
	execAll(t, db,
		fmt.Sprintf(`INSERT INTO settings (workspace_id, key, value) VALUES (%d, 'push.vapid_previous_public', 'BOldKey'),
			(%d, 'push.vapid_previous_private', 'old-private-key')`, d.ws, d.ws),
		fmt.Sprintf(`UPDATE device_push_keys SET public_key = 'BOldKey' WHERE device_id = %d`, d.device))
}

func checkPushKeys(t *testing.T, s *SQLite, d *upgradeData) {
	ctx := context.Background()
	if dev, err := s.DeviceByID(ctx, d.ws, d.ann, d.device); err != nil || dev.VAPIDKey != "BOldKey" {
		t.Errorf("ann's phone's key: %q %v", dev.VAPIDKey, err)
	}
	if d.laptop != 0 {
		// Made before keys were recorded: the pair of the time.
		if dev, err := s.DeviceByID(ctx, d.ws, d.bob, d.laptop); err != nil || dev.VAPIDKey != "BFakePublicKeyForTheUpgradeTest" {
			t.Errorf("bob's laptop's key: %q %v", dev.VAPIDKey, err)
		}
	}
}
