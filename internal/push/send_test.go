// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/store"
)

func TestDecide(t *testing.T) {
	now := int64(1000)
	active := store.User{ID: 1, Role: store.RoleMember}
	disabled := active
	disabled.DisabledAt = 5
	ok := store.Device{State: store.DeviceWaiting}
	failing := store.Device{State: store.DeviceFailing}
	for _, c := range []struct {
		name     string
		target   store.PushTarget
		device   store.Device
		priority int
		status   string
		reason   string
	}{
		{"plain", store.PushTarget{User: active, MinPriority: 1}, ok, 3, store.DeliveryQueued, ""},
		{"disabled user", store.PushTarget{User: disabled, MinPriority: 1}, ok, 5, store.DeliverySkipped, ReasonUserDisabled},
		{"muted", store.PushTarget{User: active, MinPriority: 1, MutedUntil: now + 1}, ok, 5, store.DeliverySkipped, ReasonMuted},
		{"mute over", store.PushTarget{User: active, MinPriority: 1, MutedUntil: now}, ok, 5, store.DeliveryQueued, ""},
		{"muted forever", store.PushTarget{User: active, MinPriority: 1, MutedUntil: store.MutedForever}, ok, 5, store.DeliverySkipped, ReasonMuted},
		{"below minimum", store.PushTarget{User: active, MinPriority: 4}, ok, 3, store.DeliverySkipped, ReasonBelowMinimum},
		{"none counts as 3", store.PushTarget{User: active, MinPriority: 4}, ok, 0, store.DeliverySkipped, ReasonBelowMinimum},
		{"none at minimum 3", store.PushTarget{User: active, MinPriority: 3}, ok, 0, store.DeliveryQueued, ""},
		{"at minimum", store.PushTarget{User: active, MinPriority: 4}, ok, 4, store.DeliveryQueued, ""},
		{"failing device", store.PushTarget{User: active, MinPriority: 1}, failing, 5, store.DeliverySkipped, ReasonDeviceFailing},
		{"disabled wins", store.PushTarget{User: disabled, MinPriority: 5, MutedUntil: now + 1}, failing, 1, store.DeliverySkipped, ReasonUserDisabled},
		{"muted before minimum", store.PushTarget{User: active, MinPriority: 5, MutedUntil: now + 1}, ok, 1, store.DeliverySkipped, ReasonMuted},
	} {
		status, reason := decide(c.target, c.device, c.priority, now)
		if status != c.status || reason != c.reason {
			t.Errorf("%s: %s %q, want %s %q", c.name, status, reason, c.status, c.reason)
		}
	}
	// Reading: grants, visibility, admins.
	topic := store.Topic{ID: 7, Visibility: store.VisibilityPrivate}
	if mayRead(store.PushTarget{User: active}, topic) {
		t.Error("no grant on a private topic")
	}
	if !mayRead(store.PushTarget{User: active, Grant: store.Grant{CanRead: true}}, topic) {
		t.Error("read grant")
	}
	if !mayRead(store.PushTarget{User: store.User{ID: 2, Role: store.RoleAdmin}}, topic) {
		t.Error("admin")
	}
	if !mayRead(store.PushTarget{User: active}, store.Topic{ID: 7, Visibility: store.VisibilityPublicRead}) {
		t.Error("public_read")
	}
	if !mayRead(store.PushTarget{User: disabled, Grant: store.Grant{CanRead: true}}, topic) {
		t.Error("a disabled user is decided by decide (skipped), not left out")
	}
}

// The whole path against a fake push service that decrypts with the
// subscription's keys: payload, headers, VAPID, the delivery row, the
// receipt.
func TestSendAndReceipt(t *testing.T) {
	e := newEnv(t)
	e.start()
	d, _ := e.device(e.user)
	m := e.publish("Mail server down", "SMTP port 25 not responding", 5)
	r := e.fake.next(t)
	if r.raw == nil {
		t.Fatalf("push did not decrypt (%d bytes)", len(r.body))
	}
	if len(r.body) > 4096 {
		t.Fatalf("record %d bytes", len(r.body))
	}
	p := r.payload
	if p.WebPush != 8030 || p.Notification.Title != "Mail server down" || p.Notification.Body != "SMTP port 25 not responding" ||
		p.Notification.Navigate != "https://notify.example.com/m/"+m.ID || p.Notification.Tag != Tag(e.topic.ID, m.ID) || p.Notification.Silent {
		t.Fatalf("payload %s", r.raw)
	}
	if p.Notification.Data.Skirl.ID != m.ID || p.Notification.Data.Skirl.Topic != "alerts" || p.Notification.Data.Skirl.Priority != 5 || p.Notification.Data.Skirl.Unread != 1 || len(p.Notification.Data.Skirl.Receipt) != 22 {
		t.Fatalf("skirl %+v", p.Notification.Data.Skirl)
	}
	h := r.header
	if h.Get("Content-Encoding") != "aes128gcm" || h.Get("Urgency") != "high" || h.Get("Topic") != "" || h.Get("TTL") != "259200" {
		t.Fatalf("headers %v", h)
	}
	claims := vapidClaims(t, h.Get("Authorization"), e.keys, e.clock.Now)
	if claims["sub"] != "https://notify.example.com" || claims["aud"] != e.fake.URL {
		t.Fatalf("claims %v", claims)
	}
	exp, _ := claims.GetExpirationTime()
	if got := exp.Sub(e.clock.Now()); got != 12*time.Hour {
		t.Fatalf("VAPID lifetime %s", got)
	}
	e.waitFor("sent", func() bool { rs := e.rows(m, e.user); return len(rs) == 1 && rs[0].Status == store.DeliverySent })
	if dv := e.deviceState(d.ID); dv.State != store.DeviceWaiting || dv.LastSentAt == 0 {
		t.Fatalf("device %+v", dv)
	}
	// The receipt: received, device receiving. A wrong one changes nothing.
	ctx := context.Background()
	if err := e.svc.Receipt(ctx, "not-a-token", ""); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Receipt(ctx, strings.Repeat("A", 22), ""); err != nil {
		t.Fatal(err)
	}
	if rs := e.rows(m, e.user); rs[0].Status != store.DeliverySent {
		t.Fatalf("unknown receipt changed the row: %+v", rs[0])
	}
	if err := e.svc.Receipt(ctx, p.Notification.Data.Skirl.Receipt, ""); err != nil {
		t.Fatal(err)
	}
	if rs := e.rows(m, e.user); rs[0].Status != store.DeliveryReceived || rs[0].ReceivedAt == 0 {
		t.Fatalf("after receipt %+v", rs[0])
	}
	if dv := e.deviceState(d.ID); dv.State != store.DeviceReceiving {
		t.Fatalf("device %+v", dv)
	}

	// Urgency and TTL follow the priority and the expiry; never very-low,
	// which FCM refuses (T6).
	for prio, want := range map[int]string{4: "high", 3: "normal", 0: "normal", 2: "low", 1: "low"} {
		e.publish("p", "x", prio)
		if got := e.fake.next(t).header.Get("Urgency"); got != want {
			t.Errorf("priority %d: urgency %s, want %s", prio, got, want)
		}
	}
	m2 := &store.Message{ID: "shortlived01", WorkspaceID: e.ws, TopicID: e.topic.ID, Topic: "alerts", Time: e.clock.Now().Unix(),
		Expires: e.clock.Now().Unix() + 3600, Body: "soon gone"}
	_ = e.st.InsertMessage(ctx, m2)
	e.svc.Notify(m2, e.topic)
	if got := e.fake.next(t).header.Get("TTL"); got != "3600" {
		t.Fatalf("TTL %s", got)
	}
	// Cache: no (not stored, Seq 0): not pushed.
	e.svc.Notify(&store.Message{ID: "notstored001", Topic: "alerts", Body: "x"}, e.topic)
	e.fake.none(t, 100*time.Millisecond)
}

// Mute, minimum priority, a disabled user, a failing device: skipped rows,
// no push. Someone who cannot read the topic gets no row at all.
func TestSkippedDeliveries(t *testing.T) {
	e := newEnv(t)
	e.start()
	ctx := context.Background()
	d1, _ := e.device(e.user)
	d2, _ := e.device(e.user)
	_ = e.st.SetDeviceState(ctx, d2.ID, store.DeviceFailing, ReasonGone)
	other := store.User{WorkspaceID: e.ws, Username: "bob", PasswordHash: "h", Role: store.RoleMember, CreatedAt: 1}
	_ = e.st.CreateUser(ctx, &other)
	e.device(other)
	_, _ = e.st.Subscribe(ctx, other.ID, e.topic.ID, false, 1) // subscribed, but no read access

	m := e.publish("t", "x", 3)
	e.fake.next(t) // d1
	e.waitFor("rows", func() bool { rs := e.rows(m, e.user); return len(rs) == 2 && rs[0].Status == store.DeliverySent })
	rs := e.rows(m, e.user)
	if rs[1].DeviceID != d2.ID || rs[1].Status != store.DeliverySkipped || rs[1].Reason != ReasonDeviceFailing {
		t.Fatalf("failing device row %+v", rs[1])
	}
	if rs := e.rows(m, other); len(rs) != 0 {
		t.Fatalf("rows for someone who cannot read: %+v", rs)
	}

	if err := e.st.SetSubscriptionPush(ctx, e.user.ID, e.topic.ID, 0, 4); err != nil {
		t.Fatal(err)
	}
	m = e.publish("t", "x", 3)
	e.waitFor("below minimum", func() bool { rs := e.rows(m, e.user); return len(rs) == 2 && rs[0].Reason == ReasonBelowMinimum })
	_ = e.st.SetSubscriptionPush(ctx, e.user.ID, e.topic.ID, e.clock.Now().Unix()+3600, 1)
	m = e.publish("t", "x", 5)
	e.waitFor("muted", func() bool { rs := e.rows(m, e.user); return len(rs) == 2 && rs[0].Reason == ReasonMuted })
	_ = e.st.SetSubscriptionPush(ctx, e.user.ID, e.topic.ID, 0, 1)
	now := e.clock.Now().Unix()
	_, _ = e.st.UpdateUser(ctx, e.ws, e.user.ID, store.UserChange{DisabledAt: &now})
	// Disabling ends the person's sessions and, since SEC2 (DEV1), their
	// devices with them: no row, no push.
	m = e.publish("t", "x", 5)
	e.fake.none(t, 300*time.Millisecond)
	if rs := e.rows(m, e.user); len(rs) != 0 {
		t.Fatalf("rows for a disabled person's devices: %+v", rs)
	}
	if list, _ := e.st.ListDevices(ctx, e.ws, e.user.ID); len(list) != 0 {
		t.Fatalf("a disabled person keeps %d devices", len(list))
	}
	_ = d1
}

// What each answer of the push service does (docs/specs/M4.md, section 4).
func TestResults(t *testing.T) {
	e := newEnv(t)
	e.start()
	ctx := context.Background()

	// 410: failed, device failing, open tabs told, nothing more sent.
	gone, sub := e.device(e.user)
	path := strings.TrimPrefix(sub.endpoint, e.fake.URL)
	e.fake.answer(path, 410)
	m := e.publish("t", "x", 3)
	e.fake.next(t)
	e.waitFor("failed", func() bool { rs := e.rows(m, e.user); return len(rs) == 1 && rs[0].Status == store.DeliveryFailed })
	if rs := e.rows(m, e.user); rs[0].Reason != "push service refused: 410" {
		t.Fatalf("reason %q", rs[0].Reason)
	}
	if dv := e.deviceState(gone.ID); dv.State != store.DeviceFailing || dv.StateReason != ReasonGone {
		t.Fatalf("device %+v", dv)
	}
	select {
	case id := <-e.devCh:
		if id != e.user.ID {
			t.Fatalf("told %d", id)
		}
	case <-time.After(time.Second):
		t.Fatal("open tabs not told")
	}
	m = e.publish("t", "x", 5)
	e.waitFor("skipped", func() bool { rs := e.rows(m, e.user); return len(rs) == 1 && rs[0].Reason == ReasonDeviceFailing })
	e.fake.none(t, 100*time.Millisecond)
	_ = e.st.DeleteDevice(ctx, e.ws, e.user.ID, gone.ID)

	// 400, 401, 403: failed with the status, warned once per device per hour.
	d, sub := e.device(e.user)
	path = strings.TrimPrefix(sub.endpoint, e.fake.URL)
	for _, code := range []int{403, 401, 400} {
		e.fake.answer(path, code)
		m = e.publish("t", "x", 3)
		e.fake.next(t)
		e.waitFor("refused", func() bool { rs := e.rows(m, e.user); return len(rs) == 1 && rs[0].Status == store.DeliveryFailed })
		if rs := e.rows(m, e.user); rs[0].Reason != "push service refused: "+itoa(code) {
			t.Fatalf("reason %q", rs[0].Reason)
		}
	}
	if n := strings.Count(e.logs(), "push service refused a push"); n != 1 {
		t.Fatalf("%d warnings in an hour, want 1:\n%s", n, e.logs())
	}
	if dv := e.deviceState(d.ID); dv.State == store.DeviceFailing {
		t.Fatal("a refusal made the device failing")
	}
	e.clock.advance(time.Hour)
	e.fake.answer(path, 403)
	m = e.publish("t", "x", 3)
	e.fake.next(t)
	e.waitFor("warned again", func() bool { return strings.Count(e.logs(), "push service refused a push") == 2 })

	// 413: failed, logged at error level with sizes, no content.
	e.fake.answer(path, 413)
	m = e.publish("secret title", "secret body", 3)
	e.fake.next(t)
	e.waitFor("413", func() bool { rs := e.rows(m, e.user); return len(rs) == 1 && rs[0].Status == store.DeliveryFailed })
	logs := e.logs()
	if !strings.Contains(logs, "level=ERROR") || !strings.Contains(logs, "plaintext_bytes=") || strings.Contains(logs, "secret") {
		t.Fatalf("413 log:\n%s", logs)
	}
	if strings.Contains(logs, sub.endpoint) || strings.Contains(logs, sub.p256dh()) {
		t.Fatal("endpoint or keys in the log")
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

// 429, 5xx and network errors: retried after 5 s, 30 s, 2 min, 10 min and 30 min
// (or the push service's Retry-After, up to 5 min), then failed (SEC3 E3). They never make the
// device failing.
func TestRetries(t *testing.T) {
	e := newEnv(t)
	e.start()
	d, sub := e.device(e.user)
	path := strings.TrimPrefix(sub.endpoint, e.fake.URL)

	e.fake.answer(path, 503, 500, 502, 503, 500, 503)
	m := e.publish("t", "x", 3)
	var waits []time.Duration
	for i := 0; i < 5; i++ {
		e.fake.next(t)
		waits = append(waits, e.clock.fire(t))
	}
	e.fake.next(t)
	e.waitFor("failed", func() bool { rs := e.rows(m, e.user); return len(rs) == 1 && rs[0].Status == store.DeliveryFailed })
	rs := e.rows(m, e.user)
	if want := []time.Duration{5 * time.Second, 30 * time.Second, 2 * time.Minute, 10 * time.Minute, 30 * time.Minute}; !equalDurations(waits, want) {
		t.Fatalf("waits %v, want %v", waits, want)
	}
	if rs[0].Attempts != 6 || rs[0].Reason != "push service refused: 503" {
		t.Fatalf("row %+v", rs[0])
	}
	if dv := e.deviceState(d.ID); dv.State == store.DeviceFailing {
		t.Fatal("5xx made the device failing")
	}

	// Retry-After is honoured, up to 5 minutes; then success.
	e.fake.mu.Lock()
	e.fake.headers[path] = map[string][]string{"Retry-After": {"90"}}
	e.fake.mu.Unlock()
	e.fake.answer(path, 429)
	m = e.publish("t", "x", 3)
	e.fake.next(t)
	if w := e.clock.fire(t); w != 90*time.Second {
		t.Fatalf("Retry-After 90: waited %s", w)
	}
	e.fake.mu.Lock()
	e.fake.headers[path] = map[string][]string{"Retry-After": {"3600"}}
	e.fake.mu.Unlock()
	e.fake.answer(path, 429)
	e.fake.next(t) // second attempt: 429 again, with a long Retry-After
	if w := e.clock.fire(t); w != 5*time.Minute {
		t.Fatalf("Retry-After 3600: waited %s", w)
	}
	e.fake.mu.Lock()
	delete(e.fake.headers, path)
	e.fake.mu.Unlock()
	e.fake.next(t) // third attempt: 201
	e.waitFor("sent", func() bool { rs := e.rows(m, e.user); return len(rs) == 1 && rs[0].Status == store.DeliverySent })
	if rs := e.rows(m, e.user); rs[0].Attempts != 3 {
		t.Fatalf("attempts %d", rs[0].Attempts)
	}
}

func equalDurations(a, b []time.Duration) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Removing a grant stops pushes at once: a retry checks access again.
func TestGrantRemovedStopsRetries(t *testing.T) {
	e := newEnv(t)
	e.start()
	ctx := context.Background()
	_, sub := e.device(e.user)
	path := strings.TrimPrefix(sub.endpoint, e.fake.URL)
	e.fake.answer(path, 503)
	m := e.publish("t", "x", 3)
	e.fake.next(t)
	if err := e.st.DeleteGrant(ctx, e.topic.ID, e.user.ID); err != nil {
		t.Fatal(err)
	}
	e.clock.fire(t)
	e.waitFor("stopped", func() bool { rs := e.rows(m, e.user); return len(rs) == 1 && rs[0].Status == store.DeliveryFailed })
	if rs := e.rows(m, e.user); rs[0].Reason != ReasonNoAccess {
		t.Fatalf("reason %q", rs[0].Reason)
	}
	e.fake.none(t, 100*time.Millisecond)
	// And the next message is not planned for them at all (no subscription).
	m = e.publish("t", "x", 3)
	e.fake.none(t, 100*time.Millisecond)
	if rs := e.rows(m, e.user); len(rs) != 0 {
		t.Fatalf("rows %+v", rs)
	}
}

// At most 2 sends to one push service host at once, 8 in all.
func TestConcurrencyLimits(t *testing.T) {
	e := newEnv(t)
	e.fake.hold = make(chan struct{})
	e.start()
	for i := 0; i < 6; i++ {
		e.device(e.user)
	}
	e.publish("t", "x", 3)
	time.Sleep(200 * time.Millisecond)
	e.fake.mu.Lock()
	inflight := e.fake.inflight
	e.fake.mu.Unlock()
	if inflight != 2 {
		t.Fatalf("%d sends at once to one host, want 2", inflight)
	}
	close(e.fake.hold)
	for i := 0; i < 6; i++ {
		e.fake.next(t)
	}
	if e.fake.maxSeen != 2 {
		t.Fatalf("max %d at once", e.fake.maxSeen)
	}
}

// After a restart: queued rows younger than an hour are sent (with a new
// receipt token), older ones fail with "server restarted".
func TestRestart(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	d, _ := e.device(e.user)
	m := &store.Message{ID: "beforerestar", WorkspaceID: e.ws, TopicID: e.topic.ID, Topic: "alerts", Time: e.clock.Now().Unix(),
		Expires: e.clock.Now().Unix() + 86400, Title: "From before", Body: "x"}
	_ = e.st.InsertMessage(ctx, m)
	now := e.clock.Now().Unix()
	fresh := &store.Delivery{MessageSeq: m.Seq, DeviceID: d.ID, Status: store.DeliveryQueued, ReceiptHash: "old-hash", CreatedAt: now - 60, Attempts: 1}
	stale := &store.Delivery{MessageSeq: m.Seq, DeviceID: d.ID, Status: store.DeliveryQueued, ReceiptHash: "older", CreatedAt: now - 2*3600}
	_ = e.st.CreateDeliveries(ctx, []*store.Delivery{fresh, stale})
	e.start()
	r := e.fake.next(t)
	if r.payload.Notification.Title != "From before" {
		t.Fatalf("resumed payload %s", r.raw)
	}
	e.waitFor("resumed", func() bool { got, _ := e.st.DeliveryByID(ctx, fresh.ID); return got.Status == store.DeliverySent })
	got, _ := e.st.DeliveryByID(ctx, fresh.ID)
	if got.ReceiptHash == "old-hash" || got.ReceiptHash != HashToken(r.payload.Notification.Data.Skirl.Receipt) || got.Attempts != 2 {
		t.Fatalf("resumed row %+v", got)
	}
	old, _ := e.st.DeliveryByID(ctx, stale.ID)
	if old.Status != store.DeliveryFailed || old.Reason != ReasonRestarted {
		t.Fatalf("stale row %+v", old)
	}
	e.fake.none(t, 100*time.Millisecond)
}

func TestTestNotificationAndLimit(t *testing.T) {
	e := newEnv(t)
	e.start()
	ctx := context.Background()
	d, _ := e.device(e.user)
	row, err := e.svc.Test(ctx, e.user, d)
	if err != nil || row.Status != store.DeliverySent || row.MessageSeq != 0 {
		t.Fatalf("test: %+v %v", row, err)
	}
	r := e.fake.next(t)
	if r.payload.Notification.Title != "Test notification" || !strings.HasSuffix(r.payload.Notification.Navigate, "/settings") {
		t.Fatalf("test payload %s", r.raw)
	}
	for i := 1; i < 6; i++ {
		if ok, _ := e.svc.AllowTest(e.user.ID); !ok {
			t.Fatalf("test %d refused", i)
		}
	}
	if ok, _ := e.svc.AllowTest(e.user.ID); !ok {
		t.Fatal("sixth refused")
	}
	if ok, wait := e.svc.AllowTest(e.user.ID); ok || wait <= 0 {
		t.Fatalf("seventh in a minute allowed (%v, %s)", ok, wait)
	}
	e.clock.advance(10 * time.Second)
	if ok, _ := e.svc.AllowTest(e.user.ID); !ok {
		t.Fatal("refused after the wait")
	}
	// A failing device: skipped, nothing sent.
	_ = e.st.SetDeviceState(ctx, d.ID, store.DeviceFailing, ReasonGone)
	row, _ = e.svc.Test(ctx, e.user, d)
	if row.Status != store.DeliverySkipped {
		t.Fatalf("failing device test %+v", row)
	}
}

func TestLoadKeysIsStable(t *testing.T) {
	e := newEnv(t)
	again, err := LoadKeys(context.Background(), e.st, e.ws)
	if err != nil || !again.Equal(e.keys) {
		t.Fatalf("keys changed: %v", err)
	}
	rows, _ := e.st.Settings(context.Background(), e.ws, "push.")
	if rows[SettingPublicKey] != e.keys.PublicKeyString() || !strings.Contains(rows[SettingPrivateKey], "PRIVATE KEY") {
		t.Fatal("settings")
	}
}

// Quiet hours: a message below their priority is skipped with the reason,
// one at or above it is sent (docs/specs/M6b.md, section 7).
func TestQuietHoursSkip(t *testing.T) {
	e := newEnv(t)
	e.start()
	ctx := context.Background()
	e.device(e.user)
	local := e.clock.Now().In(time.UTC)
	m0 := local.Hour()*60 + local.Minute()
	q := store.QuietHours{Enabled: true, Start: m0, End: (m0 + 60) % (24 * 60), Days: 0x7f, Timezone: "UTC", MinPriority: 4}
	if err := e.st.SetQuietHours(ctx, e.user.ID, q, 1); err != nil {
		t.Fatal(err)
	}
	m := e.publish("t", "quiet", 3)
	e.waitFor("quiet hours", func() bool { rs := e.rows(m, e.user); return len(rs) == 1 && rs[0].Reason == ReasonQuietHours })
	e.fake.none(t, 100*time.Millisecond)
	m = e.publish("t", "loud", 4)
	e.fake.next(t)
	e.waitFor("sent", func() bool { rs := e.rows(m, e.user); return len(rs) == 1 && rs[0].Status != store.DeliverySkipped })
	// Off again: sent.
	q.Enabled = false
	_ = e.st.SetQuietHours(ctx, e.user.ID, q, 2)
	e.publish("t", "after", 3)
	e.fake.next(t)
}
