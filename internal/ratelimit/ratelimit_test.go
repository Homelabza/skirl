// SPDX-License-Identifier: AGPL-3.0-only

package ratelimit

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/durations"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func newTest(cfg Config) (*Limiter, *clock) {
	c := &clock{t: time.Unix(1_800_000_000, 0)}
	return New(cfg, c.now), c
}

var (
	anonA = Visitor{Addr: netip.MustParseAddr("192.0.2.1")}
	anonB = Visitor{Addr: netip.MustParseAddr("192.0.2.2")}
	userA = Visitor{UserID: 1, Addr: netip.MustParseAddr("192.0.2.1")}
)

func TestRequestBucketsMatchNtfyDefaults(t *testing.T) {
	l, c := newTest(DefaultConfig())
	for i := 1; i <= 60; i++ {
		if ok, _ := l.AllowRequest(anonA); !ok {
			t.Fatalf("request %d refused; the anonymous burst is 60", i)
		}
	}
	ok, wait := l.AllowRequest(anonA)
	if ok || wait <= 0 || wait > 5*time.Second {
		t.Fatalf("request 61: ok=%v retry after %v; want refused, about 5s", ok, wait)
	}
	if ok, _ := l.AllowRequest(anonB); !ok {
		t.Fatal("another address shares the bucket")
	}
	if ok, _ := l.AllowRequest(userA); !ok {
		t.Fatal("a signed-in user shares the anonymous bucket of their address")
	}
	c.add(5 * time.Second)
	if ok, _ := l.AllowRequest(anonA); !ok {
		t.Fatal("no request back after 5s")
	}
	if ok, _ := l.AllowRequest(anonA); ok {
		t.Fatal("two requests back after 5s")
	}
	// Signed-in users: 600, then one every 0.5 s.
	userB := Visitor{UserID: 2, Addr: anonA.Addr}
	for i := 1; i <= 600; i++ {
		if ok, _ := l.AllowRequest(userB); !ok {
			t.Fatalf("authenticated request %d refused", i)
		}
	}
	if ok, _ := l.AllowRequest(userB); ok {
		t.Fatal("authenticated request 601 allowed")
	}
	c.add(500 * time.Millisecond)
	if ok, _ := l.AllowRequest(userB); !ok {
		t.Fatal("no authenticated request back after 0.5s")
	}
}

func TestIPv6VisitorsAreGroupedBy64(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Anonymous.RequestBurst = 1
	l, _ := newTest(cfg)
	a := Visitor{Addr: netip.MustParseAddr("2001:db8:25:86:1::1")}
	b := Visitor{Addr: netip.MustParseAddr("2001:db8:25:86:2::1")}
	other := Visitor{Addr: netip.MustParseAddr("2001:db8:25:87::1")}
	if ok, _ := l.AllowRequest(a); !ok {
		t.Fatal()
	}
	if ok, _ := l.AllowRequest(b); ok {
		t.Fatal("same /64 counted separately")
	}
	if ok, _ := l.AllowRequest(other); !ok {
		t.Fatal("different /64 shares the bucket")
	}
	v4 := Visitor{Addr: netip.MustParseAddr("::ffff:192.0.2.9")}
	if v4.key() != "a192.0.2.9/32" {
		t.Fatalf("mapped IPv4 key %q", v4.key())
	}
}

func TestSubscriptions(t *testing.T) {
	cfg := DefaultConfig()
	l, c := newTest(cfg)
	var releases []func()
	for i := 1; i <= 30; i++ {
		r, ok := l.AcquireSubscription(anonA)
		if !ok {
			t.Fatalf("subscription %d refused", i)
		}
		releases = append(releases, r)
	}
	if _, ok := l.AcquireSubscription(anonA); ok {
		t.Fatal("subscription 31 allowed")
	}
	releases[0]()
	releases[0]() // a second call must not free another slot
	again, ok := l.AcquireSubscription(anonA)
	if !ok {
		t.Fatal("slot not freed")
	}
	releases[0] = again
	if _, ok := l.AcquireSubscription(anonA); ok {
		t.Fatal("release freed two slots")
	}
	// Open subscriptions keep a visitor through a sweep.
	c.add(2 * IdleAfter)
	l.Sweep()
	if v, _ := l.Len(); v != 1 {
		t.Fatalf("%d visitors after sweep; the one with open subscriptions must stay", v)
	}
	for _, r := range releases {
		r()
	}
	c.add(IdleAfter)
	l.Sweep()
	if v, _ := l.Len(); v != 0 {
		t.Fatalf("%d visitors after an idle hour", v)
	}
}

func TestTopicCreationOnlyLimitsSignedInVisitors(t *testing.T) {
	l, c := newTest(DefaultConfig())
	for i := 1; i <= 100; i++ {
		if ok, _ := l.AllowTopicCreation(userA); !ok {
			t.Fatalf("topic %d refused", i)
		}
	}
	ok, wait := l.AllowTopicCreation(userA)
	if ok || wait <= 0 || wait > time.Minute {
		t.Fatalf("topic 101: ok=%v wait=%v", ok, wait)
	}
	c.add(time.Minute)
	if ok, _ := l.AllowTopicCreation(userA); !ok {
		t.Fatal("no topic back after a minute")
	}
	if ok, _ := l.AllowTopicCreation(anonA); !ok {
		t.Fatal("anonymous visitors have no topic bucket (they cannot create topics anyway)")
	}
}

func TestFailedLoginWindow(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Disabled = true                                                // does not switch this limit off
	cfg.Exempt = []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")} // nor does an exemption
	l, c := newTest(cfg)
	a := anonA.Addr
	for i := 1; i <= 10; i++ {
		if !tokenFailed(l, a) {
			t.Fatalf("attempt %d refused", i)
		}
		c.add(time.Second)
	}
	ok, wait := tokenAllowed(l, a)
	if ok || wait != 10*time.Minute-10*time.Second {
		t.Fatalf("after 10 failures: ok=%v wait=%v; want refused until the window ends", ok, wait)
	}
	if ok, _ := tokenAllowed(l, anonB.Addr); !ok {
		t.Fatal("another address is refused")
	}
	c.add(wait - time.Second)
	if ok, _ := tokenAllowed(l, a); ok {
		t.Fatal("allowed before the window ended")
	}
	c.add(time.Second)
	if ok, _ := tokenAllowed(l, a); !ok {
		t.Fatal("still refused after the window")
	}
	l.Sweep()
	tokenFailed(l, a)            // starts a new window
	if _, n := l.Len(); n != 2 { // and anonB's probe, at 0 until it ends
		t.Fatalf("%d login windows", n)
	}
	c.add(10 * time.Minute)
	l.Sweep()
	if _, n := l.Len(); n != 0 {
		t.Fatal("ended window kept after sweep")
	}
}

func TestDisabledAndExempt(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Anonymous.RequestBurst, cfg.Anonymous.Subscriptions = 1, 1
	cfg.Exempt = []netip.Prefix{netip.MustParsePrefix("192.0.2.2/32")}
	l, _ := newTest(cfg)
	for range 5 {
		if ok, _ := l.AllowRequest(anonB); !ok {
			t.Fatal("exempt address limited")
		}
		if _, ok := l.AcquireSubscription(anonB); !ok {
			t.Fatal("exempt address limited")
		}
	}
	cfg.Disabled = true
	l, _ = newTest(cfg)
	for range 5 {
		if ok, _ := l.AllowRequest(anonA); !ok {
			t.Fatal("--no-rate-limit still limits requests")
		}
	}
	// 0 turns a single limit off.
	cfg = DefaultConfig()
	cfg.Anonymous.RequestBurst = 0
	l, _ = newTest(cfg)
	for range 100 {
		if ok, _ := l.AllowRequest(anonA); !ok {
			t.Fatal("burst 0 should mean no limit")
		}
	}
}

func TestSettingsRoundTrip(t *testing.T) {
	c, err := FromSettings(DefaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	d := DefaultConfig()
	if c.Anonymous != d.Anonymous || c.Authenticated != d.Authenticated || c.FailedLogins != d.FailedLogins || c.FailedLoginWindow != d.FailedLoginWindow || len(c.Exempt) != 0 {
		t.Fatalf("defaults do not round-trip: %+v", c)
	}
	c, err = FromSettings(map[string]string{KeyAnonRequestBurst: "5", KeyAuthRequestEvery: "2s", KeyExempt: "10.1.2.3, 2001:db8::/48"})
	if err != nil || c.Anonymous.RequestBurst != 5 || c.Authenticated.RequestEvery != 2*time.Second || len(c.Exempt) != 2 ||
		c.Exempt[0].String() != "10.1.2.3/32" || c.Anonymous.Subscriptions != 30 {
		t.Fatalf("FromSettings = %+v, %v", c, err)
	}
	for k, v := range map[string]string{KeyAnonRequestBurst: "-1", KeyAnonRequestEvery: "5", KeyAuthTopicEvery: "-1m", KeyExempt: "nope", KeyFailedLogins: "ten"} {
		if _, err := FromSettings(map[string]string{k: v}); err == nil {
			t.Errorf("%s = %q accepted", k, v)
		}
	}
	if _, err := FromSettings(map[string]string{KeyAnonRequestEvery: "5"}); err == nil || !strings.Contains(err.Error(), "5 seconds, 500 ms or 10 minutes") {
		t.Errorf("the error names no time as people write it: %v", err)
	}
}

// The times read as people write them (RC1, the review of PR 31, item 4):
// shown "1 minute", taken as "2 minutes" or Go's "1m0s", and kept as Go
// writes them, which every release reads.
func TestSettingsTimesAsPeopleWriteThem(t *testing.T) {
	shown := map[string]string{}
	for k, v := range DefaultSettings() {
		shown[k] = Readable(k, v)
	}
	want := map[string]string{KeyAnonRequestEvery: "5 seconds", KeyAuthRequestEvery: "500 ms", KeyAuthTopicEvery: "1 minute", KeyFailedLoginWindow: "10 minutes",
		KeyAnonRequestBurst: "60", KeyExempt: ""}
	for k, v := range want {
		if shown[k] != v {
			t.Errorf("%s shows %q, want %q", k, shown[k], v)
		}
	}
	c, err := FromSettings(shown)
	if err != nil || c.Authenticated.TopicEvery != time.Minute || c.FailedLoginWindow != 10*time.Minute || c.Authenticated.RequestEvery != 500*time.Millisecond {
		t.Fatalf("what is shown does not read back: %+v, %v", c, err)
	}
	for in, kept := range map[string]string{"2 minutes": "2m0s", " 1m0s ": "1m0s", "90 seconds": "1m30s", "1 hour and 30 minutes": "1h30m0s", "0": "0s"} {
		got := Stored(KeyAuthTopicEvery, in)
		if got != kept {
			t.Errorf("Stored(%q) = %q, want %q", in, got, kept)
		}
		if d, err := time.ParseDuration(got); err != nil || Readable(KeyAuthTopicEvery, got) != durations.Format(d) {
			t.Errorf("%q is kept as %q, which an older release cannot read or which reads back differently", in, got)
		}
	}
	if Stored(KeyAnonRequestBurst, " 7 ") != "7" || Readable(KeyAnonRequestBurst, "7") != "7" || Stored(KeyAuthTopicEvery, "often") != "often" {
		t.Error("a value that is not a time is changed")
	}
}

func TestClientAddr(t *testing.T) {
	trusted := Proxy{Enabled: true, Trusted: PrivateRanges()}
	cases := []struct {
		name   string
		remote string
		xff    []string
		proxy  Proxy
		want   string
	}{
		{"no proxy flag: header ignored", "203.0.113.5:4000", []string{"198.51.100.1"}, Proxy{}, "203.0.113.5"},
		{"proxy flag, from loopback proxy", "127.0.0.1:4000", []string{"198.51.100.1"}, trusted, "198.51.100.1"},
		{"right-most untrusted wins", "127.0.0.1:4000", []string{"198.51.100.1, 203.0.113.9, 10.0.0.2"}, trusted, "203.0.113.9"},
		{"several headers", "10.0.0.1:1", []string{"198.51.100.1", "203.0.113.9"}, trusted, "203.0.113.9"},
		{"connection not from a trusted proxy: header ignored", "203.0.113.5:4000", []string{"198.51.100.1"}, trusted, "203.0.113.5"},
		{"all hops trusted: left-most", "127.0.0.1:1", []string{"192.168.1.5, 10.0.0.2"}, trusted, "192.168.1.5"},
		{"no header", "127.0.0.1:1", nil, trusted, "127.0.0.1"},
		{"garbage entries skipped", "127.0.0.1:1", []string{"unknown, 198.51.100.1, ???"}, trusted, "198.51.100.1"},
		{"ports and brackets", "[::1]:1", []string{"[2001:db8::1]:443, 198.51.100.1:80"}, trusted, "198.51.100.1"},
		{"ipv6 client", "[::1]:1", []string{"2001:db8::1"}, trusted, "2001:db8::1"},
		{"custom trusted list", "203.0.113.5:1", []string{"198.51.100.1"}, Proxy{Enabled: true, Trusted: mustPrefixes("203.0.113.0/24")}, "198.51.100.1"},
		{"mapped ipv4 remote", "[::ffff:127.0.0.1]:1", []string{"198.51.100.1"}, trusted, "198.51.100.1"},
	}
	for _, c := range cases {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = c.remote
		for _, h := range c.xff {
			r.Header.Add("X-Forwarded-For", h)
		}
		if got := ClientAddr(r, c.proxy); got.String() != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
	if _, err := ParsePrefixes("10.0.0.0/8, ::1, x"); err == nil {
		t.Error("ParsePrefixes accepted garbage")
	}
}

func TestConcurrentUse(t *testing.T) {
	l, _ := newTest(DefaultConfig())
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Go(func() {
			v := Visitor{UserID: int64(i % 3), Addr: netip.AddrFrom4([4]byte{192, 0, 2, byte(i)})}
			for range 200 {
				l.AllowRequest(v)
				l.AllowTopicCreation(v)
				if r, ok := l.AcquireSubscription(v); ok {
					r()
				}
				tokenFailed(l, v.Addr)
				tokenAllowed(l, v.Addr)
				passwordFailed(l, v.Addr, "ops")
				if at, _, _ := l.ReservePassword(v.Addr, "ops"); at != nil {
					at.Right()
				}
				l.Sweep()
			}
		})
	}
	wg.Wait()
}

func TestForwardedHost(t *testing.T) {
	p := Proxy{Enabled: true, Trusted: PrivateRanges()}
	req := func(remote string, fwd ...string) *http.Request {
		r := httptest.NewRequest(http.MethodGet, "http://inside:8080/", nil)
		r.RemoteAddr = remote
		for _, f := range fwd {
			r.Header.Add("X-Forwarded-Host", f)
		}
		return r
	}
	if got := p.ForwardedHost(req("10.0.0.2:1234", "notify.example.com")); got != "notify.example.com" {
		t.Errorf("trusted proxy: %q", got)
	}
	if got := p.ForwardedHost(req("10.0.0.2:1234", "a.example, b.example")); got != "b.example" {
		t.Errorf("the nearest proxy's value: %q", got)
	}
	if got := p.ForwardedHost(req("203.0.113.9:1234", "evil.example")); got != "inside:8080" {
		t.Errorf("untrusted sender: %q", got)
	}
	if got := (Proxy{Trusted: PrivateRanges()}).ForwardedHost(req("10.0.0.2:1234", "notify.example.com")); got != "inside:8080" {
		t.Errorf("--behind-proxy off: %q", got)
	}
	if got := p.ForwardedHost(req("10.0.0.2:1234")); got != "inside:8080" {
		t.Errorf("no header: %q", got)
	}
}

func TestForwardedHTTPS(t *testing.T) {
	p := Proxy{Enabled: true, Trusted: PrivateRanges()}
	req := func(remote string, protos ...string) *http.Request {
		r := httptest.NewRequest(http.MethodGet, "http://inside:8080/", nil)
		r.RemoteAddr = remote
		for _, v := range protos {
			r.Header.Add("X-Forwarded-Proto", v)
		}
		return r
	}
	for _, c := range []struct {
		name   string
		p      Proxy
		remote string
		protos []string
		want   bool
	}{
		{"https from a trusted proxy", p, "10.0.0.2:1", []string{"https"}, true},
		// Traefik says wss for a WebSocket upgrade over TLS.
		{"wss from a trusted proxy", p, "10.0.0.2:1", []string{"wss"}, true},
		{"ws", p, "10.0.0.2:1", []string{"ws"}, false},
		{"http", p, "10.0.0.2:1", []string{"http"}, false},
		{"the nearest proxy's value counts", p, "10.0.0.2:1", []string{"https, http"}, false},
		{"untrusted sender", p, "203.0.113.9:1", []string{"https"}, false},
		{"--behind-proxy off", Proxy{Trusted: PrivateRanges()}, "10.0.0.2:1", []string{"https"}, false},
		{"no header", p, "10.0.0.2:1", nil, false},
	} {
		if got := c.p.ForwardedHTTPS(req(c.remote, c.protos...)); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

// Admin → Settings: new limits apply at once; open subscriptions still count.
func TestSetConfig(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Anonymous.RequestBurst, cfg.Anonymous.RequestEvery = 1, time.Hour
	l, _ := newTest(cfg)
	if ok, _ := l.AllowRequest(anonA); !ok {
		t.Fatal("first request refused")
	}
	if ok, _ := l.AllowRequest(anonA); ok {
		t.Fatal("burst of 1 allowed two")
	}
	release, _ := l.AcquireSubscription(userA)

	next := cfg
	next.Anonymous.RequestBurst = 3
	next.Authenticated.Subscriptions = 1
	next.Disabled = true // never taken from here: it is --no-rate-limit
	l.SetConfig(next)
	if l.Config().Disabled || l.Config().Anonymous.RequestBurst != 3 {
		t.Fatalf("config %+v", l.Config())
	}
	for i := range 3 {
		if ok, _ := l.AllowRequest(anonA); !ok {
			t.Fatalf("request %d under the new burst refused", i+1)
		}
	}
	if _, ok := l.AcquireSubscription(userA); ok {
		t.Fatal("the open subscription was forgotten: a second one under a cap of 1")
	}
	release()
	if _, ok := l.AcquireSubscription(userA); !ok {
		t.Fatal("slot not freed after the change")
	}
}
