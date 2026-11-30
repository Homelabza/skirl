// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"context"
	"crypto/ecdsa"
	"math/rand/v2"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	webpush "github.com/ergochat/webpush-go/v2"
	jwt "github.com/golang-jwt/jwt/v5"

	"github.com/homelabza/skirl/internal/store"
)

// RC1, item 1.4: Apple asks senders not to refresh their VAPID token more
// than once an hour, and the push library signed a new one for every push.
// A token is now signed once per push service origin, key pair and subject
// and reused for vapidReuse; the fake push service fails any test that
// sends a new one sooner than Apple's hour (helpers_test.go, checkRefresh).

// tokenOf checks a header's signature with keys, as a push service does,
// and returns its claims without judging them by the real clock (the
// tests' clocks are their own).
func tokenOf(t *testing.T, header string, keys *webpush.VAPIDKeys) (aud, sub string, exp int64) {
	t.Helper()
	tok, key, ok := strings.Cut(strings.TrimPrefix(header, "vapid t="), ", k=")
	if !ok || !strings.HasPrefix(header, "vapid t=") || key != keys.PublicKeyString() {
		t.Fatalf("authorization header %q", header)
	}
	pub := keys.PrivateKey().Public().(*ecdsa.PublicKey)
	parsed, err := jwt.Parse(tok, func(*jwt.Token) (any, error) { return pub, nil },
		jwt.WithValidMethods([]string{"ES256"}), jwt.WithoutClaimsValidation())
	if err != nil {
		t.Fatalf("VAPID token: %v", err)
	}
	c := parsed.Claims.(jwt.MapClaims)
	e, err := c.GetExpirationTime()
	if err != nil || e == nil {
		t.Fatalf("exp: %v", err)
	}
	aud, _ = c["aud"].(string)
	sub, _ = c["sub"].(string)
	return aud, sub, e.Unix()
}

func mustURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func newKeys(t *testing.T) *webpush.VAPIDKeys {
	t.Helper()
	k, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// One token per origin, key and subject within the window, a new one at
// its end, and each valid for vapidLifetime from its signing.
func TestRC1_VAPIDTokenIsReusedWithinTheWindow(t *testing.T) {
	c := newVAPIDTokens()
	keys := newKeys(t)
	t0 := time.Unix(1_800_000_000, 0)
	ep := mustURL(t, "https://web.push.apple.com/QGuQyavXutnMH8ZMm2b")
	first, err := c.authorization(ep, "https://notify.example.com", keys, t0)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, exp := tokenOf(t, first, keys); exp != t0.Add(vapidLifetime).Unix() {
		t.Fatalf("exp %d, want %d", exp, t0.Add(vapidLifetime).Unix())
	}
	// Another device of the same push service, within the window.
	other := mustURL(t, "https://web.push.apple.com/another-device")
	for _, at := range []time.Duration{0, time.Second, time.Hour, vapidReuse - time.Second} {
		for _, e := range []*url.URL{ep, other} {
			got, err := c.authorization(e, "https://notify.example.com", keys, t0.Add(at))
			if err != nil || got != first {
				t.Fatalf("at +%s to %s: a new token (%v)", at, e, err)
			}
		}
	}
	next, err := c.authorization(ep, "https://notify.example.com", keys, t0.Add(vapidReuse))
	if err != nil || next == first {
		t.Fatalf("at the window's end: the same token (%v)", err)
	}
	if _, _, exp := tokenOf(t, next, keys); exp != t0.Add(vapidReuse+vapidLifetime).Unix() {
		t.Fatalf("the new token's exp %d", exp)
	}
	if c.signs != 2 {
		t.Fatalf("%d tokens signed, want 2", c.signs)
	}
	// Within every service's limits, and replaced no sooner than Apple asks.
	if vapidLifetime > 24*time.Hour || vapidReuse < appleRefresh || vapidReuse >= vapidLifetime {
		t.Fatalf("lifetime %s, reuse %s", vapidLifetime, vapidReuse)
	}
}

// The aud is always the origin of the endpoint the push goes to (RFC 8292,
// 2), so each host of Microsoft's has its own token, and every endpoint of
// one push service shares one.
func TestRC1_VAPIDAudienceIsTheEndpointsOrigin(t *testing.T) {
	c := newVAPIDTokens()
	keys := newKeys(t)
	now := time.Unix(1_800_000_000, 0)
	for _, tc := range []struct{ endpoint, aud string }{
		{"https://fcm.googleapis.com/fcm/send/dQw4w9WgXcQ:APA91b", "https://fcm.googleapis.com"},
		{"https://fcm.googleapis.com/wp/another", "https://fcm.googleapis.com"},
		{"https://updates.push.services.mozilla.com/wpush/v2/gAAAAA", "https://updates.push.services.mozilla.com"},
		{"https://web.push.apple.com/QGuQyavXutnMH8ZMm2b", "https://web.push.apple.com"},
		{"https://wns2-am3p.notify.windows.com/w/?token=BQYAAAB", "https://wns2-am3p.notify.windows.com"},
		{"https://wns2-par02p.notify.windows.com/w/?token=BQYAAAC", "https://wns2-par02p.notify.windows.com"},
		// Written with the default port or in capitals: the origin as the
		// service itself serialises it.
		{"https://Web.Push.Apple.com:443/x", "https://web.push.apple.com"},
		{"http://127.0.0.1:18491/push/a", "http://127.0.0.1:18491"},
		{"http://[::1]/push/a", "http://[::1]"},
	} {
		h, err := c.authorization(mustURL(t, tc.endpoint), "https://notify.example.com", keys, now)
		if err != nil {
			t.Fatal(err)
		}
		if aud, _, _ := tokenOf(t, h, keys); aud != tc.aud {
			t.Errorf("%s: aud %q, want %q", tc.endpoint, aud, tc.aud)
		}
	}
	// Seven origins (the capitalised Apple one is Apple's): seven tokens.
	if c.signs != 7 {
		t.Fatalf("%d tokens signed, want 7", c.signs)
	}
}

// A token is for one key pair and one subject: another of either signs
// another token, and each verifies with its own key only.
func TestRC1_VAPIDTokenIsPerKeyAndSubject(t *testing.T) {
	c := newVAPIDTokens()
	a, b := newKeys(t), newKeys(t)
	now := time.Unix(1_800_000_000, 0)
	ep := mustURL(t, "https://fcm.googleapis.com/fcm/send/x")
	ha, _ := c.authorization(ep, "https://notify.example.com", a, now)
	hb, _ := c.authorization(ep, "https://notify.example.com", b, now)
	hs, _ := c.authorization(ep, "https://skirl.lan.example", a, now)
	hm, _ := c.authorization(ep, "admin@example.com", a, now)
	if ha == hb || ha == hs || ha == hm || hs == hm {
		t.Fatal("a token was shared by two keys or two subjects")
	}
	tokenOf(t, ha, a)
	tokenOf(t, hb, b)
	if _, sub, _ := tokenOf(t, hs, a); sub != "https://skirl.lan.example" {
		t.Fatalf("sub %q", sub)
	}
	// As the push library made it: anything but an https URL is a mailto.
	if _, sub, _ := tokenOf(t, hm, a); sub != "mailto:admin@example.com" {
		t.Fatalf("sub %q", sub)
	}
}

// Two sends at once to one push service make one token.
func TestRC1_VAPIDConcurrentSendsMakeOneToken(t *testing.T) {
	c := newVAPIDTokens()
	keys := newKeys(t)
	now := time.Unix(1_800_000_000, 0)
	start := make(chan struct{})
	var wg sync.WaitGroup
	got := make([]string, 32)
	for i := range got {
		wg.Go(func() {
			<-start
			h, err := c.authorization(mustURL(t, "https://web.push.apple.com/device"+string(rune('a'+i%26))), "https://notify.example.com", keys, now)
			if err != nil {
				t.Error(err)
			}
			got[i] = h
		})
	}
	close(start)
	wg.Wait()
	for i, h := range got {
		if h != got[0] {
			t.Fatalf("send %d had another token", i)
		}
	}
	if c.signs != 1 {
		t.Fatalf("%d tokens signed, want 1", c.signs)
	}
}

// Whatever the clock does, a token sent is valid when sent: its exp is
// after now and no more than vapidLifetime ahead, with at least
// vapidLifetime-vapidReuse left. A jump forward past the window or back
// before the signing gets a new token; within the window it is kept.
func TestRC1_VAPIDTokenNeverOutlivesItsExp(t *testing.T) {
	c := newVAPIDTokens()
	keys := newKeys(t)
	ep := mustURL(t, "https://web.push.apple.com/device")
	now := time.Unix(1_800_000_000, 0)
	check := func(what string) string {
		t.Helper()
		h, err := c.authorization(ep, "https://notify.example.com", keys, now)
		if err != nil {
			t.Fatal(err)
		}
		_, _, exp := tokenOf(t, h, keys)
		left := time.Duration(exp-now.Unix()) * time.Second
		if left <= vapidLifetime-vapidReuse || left > vapidLifetime {
			t.Fatalf("%s: the token sent has %s left, want (%s, %s]", what, left, vapidLifetime-vapidReuse, vapidLifetime)
		}
		return h
	}
	first := check("first")
	now = now.Add(13 * time.Hour) // past the first token's exp
	if check("13 hours forward") == first {
		t.Fatal("a token was sent after its exp")
	}
	jumped := check("again")
	now = now.Add(vapidReuse - time.Second) // forward, within the window: kept
	if check("within the window") != jumped {
		t.Fatal("a new token within the window")
	}
	now = now.Add(-5 * time.Hour) // back: its exp would be 17 hours ahead
	if check("5 hours back") == jumped {
		t.Fatal("a token was kept across a jump back")
	}
	// Random jumps, forward and back by up to two days, and small steps.
	r := rand.New(rand.NewPCG(1, 2))
	now = time.Unix(1_800_000_000, 0)
	for i := range 2000 {
		if r.IntN(3) == 0 {
			now = now.Add(time.Duration(r.Int64N(int64(96*time.Hour))) - 48*time.Hour)
		} else {
			now = now.Add(time.Duration(r.Int64N(int64(30 * time.Minute))))
		}
		check("step " + strconv.Itoa(i))
	}
}

// Tokens out of use are dropped when another is signed, so the cache does
// not grow with keys replaced or push services no longer used.
func TestRC1_VAPIDOldTokensAreDropped(t *testing.T) {
	c := newVAPIDTokens()
	now := time.Unix(1_800_000_000, 0)
	for range 5 {
		if _, err := c.authorization(mustURL(t, "https://fcm.googleapis.com/x"), "https://notify.example.com", newKeys(t), now); err != nil {
			t.Fatal(err)
		}
	}
	if len(c.tokens) != 5 {
		t.Fatalf("%d tokens", len(c.tokens))
	}
	now = now.Add(vapidReuse)
	if _, err := c.authorization(mustURL(t, "https://web.push.apple.com/x"), "https://notify.example.com", newKeys(t), now); err != nil {
		t.Fatal(err)
	}
	if len(c.tokens) != 1 {
		t.Fatalf("%d tokens kept, want the one in use", len(c.tokens))
	}
}

// The whole path: pushes to one push service within the window carry one
// token, also to two devices at once and across a retry; the next after
// the window a new one, valid for vapidLifetime from then. The fake
// fails the test for a token replaced within Apple's hour.
func TestRC1_PushesReuseTheVAPIDToken(t *testing.T) {
	e := newEnv(t)
	e.start()
	e.device(e.user)
	e.device(e.user)
	t0 := e.clock.Now()
	var headers []string
	for range 3 {
		e.publish("p", "x", 3)
		headers = append(headers, e.fake.next(t).header.Get("Authorization"), e.fake.next(t).header.Get("Authorization"))
	}
	// A retry, 5 seconds on.
	d, _ := e.device(e.user)
	path := strings.TrimPrefix(d.Endpoint, e.fake.URL)
	e.fake.answer(path, 503)
	e.publish("retried", "x", 3)
	for range 3 {
		headers = append(headers, e.fake.next(t).header.Get("Authorization"))
	}
	e.clock.fire(t)
	headers = append(headers, e.fake.next(t).header.Get("Authorization"))
	for i, h := range headers {
		if h != headers[0] {
			t.Fatalf("push %d carried another token", i)
		}
	}
	if _, _, exp := tokenOf(t, headers[0], e.keys); exp != t0.Add(vapidLifetime).Unix() {
		t.Fatalf("exp %d", exp)
	}

	e.clock.advance(vapidReuse)
	e.publish("later", "x", 3)
	later := e.fake.next(t).header.Get("Authorization")
	if later == headers[0] {
		t.Fatal("the token was kept past the window")
	}
	if _, _, exp := tokenOf(t, later, e.keys); exp != e.clock.Now().Add(vapidLifetime).Unix() {
		t.Fatalf("exp %d", exp)
	}
	for range 2 {
		if h := e.fake.next(t).header.Get("Authorization"); h != later {
			t.Fatal("pushes of one moment carried two tokens")
		}
	}
	e.fake.mu.Lock()
	n := e.fake.newTokens
	e.fake.mu.Unlock()
	if n != 2 {
		t.Fatalf("the push service saw %d tokens, want 2", n)
	}
}

// Across a replacement of the key pair (rotate.go): a device still on the
// previous pair gets the previous pair's token, one on the current pair
// its own, never the other's, even within the window.
func TestRC1_RotationNeverReusesTheOldKeysToken(t *testing.T) {
	e := newEnv(t)
	e.start()
	ctx := context.Background()
	old := e.keys
	e.strictDevice(old.PublicKeyString())
	e.publish("before", "x", 3)
	before := e.fake.next(t).header.Get("Authorization")
	tokenOf(t, before, old)

	if _, err := e.svc.RotateKeys(ctx); err != nil {
		t.Fatal(err)
	}
	cur, err := LoadKeys(ctx, e.st, e.ws)
	if err != nil {
		t.Fatal(err)
	}
	// A device that turned notifications on after the replacement.
	path := "/push/new"
	sub := e.moveTo(path, cur.PublicKeyString())
	nd := &store.Device{WorkspaceID: e.ws, UserID: e.user.ID, Label: "New", Origin: "https://notify.example.com",
		Endpoint: sub.endpoint, P256dh: sub.p256dh(), Auth: sub.authKey(), VAPIDKey: cur.PublicKeyString(), CreatedAt: 1, LastSeenAt: 1}
	if _, err := e.st.RegisterDevice(ctx, nd, MaxDevices); err != nil {
		t.Fatal(err)
	}
	e.publish("after", "x", 3)
	for range 2 {
		r := e.fake.next(t)
		h := r.header.Get("Authorization")
		switch {
		case r.path == path:
			if h == before {
				t.Fatal("the device on the new key was sent the old key's token")
			}
			tokenOf(t, h, cur)
		case h != before:
			// Within the window, the device on the old key keeps its token.
			t.Fatal("the device on the old key got a new token within the window")
		}
		if r.raw == nil {
			t.Fatalf("push to %s was refused", r.path)
		}
	}
}
