// SPDX-License-Identifier: AGPL-3.0-only

package ratelimit

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"
)

func reqFrom(remote string, xff ...string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = remote
	for _, v := range xff {
		r.Header.Add("X-Forwarded-For", v)
	}
	return r
}

// AUTH8: which address failures count against.
func TestFailureAddr(t *testing.T) {
	trusted := Proxy{Enabled: true, Trusted: mustPrefixes("172.18.0.2/32")}
	off := Proxy{}
	untrusted := Proxy{Enabled: true, Trusted: DefaultTrusted()}
	a := FailureAddr(reqFrom("172.18.0.2:1", "198.51.100.7"), off)
	if !standInRange.Contains(a) {
		t.Fatalf("proxy mode off, a forwarded address: %v, want a stand-in", a)
	}
	for _, c := range []struct {
		name string
		got  netip.Addr
		want string // "" a stand-in equal to a, "other" another stand-in, else the address
	}{
		{"the same client again", FailureAddr(reqFrom("172.18.0.2:2", "198.51.100.7"), off), ""},
		{"the same client, the proxy not trusted", FailureAddr(reqFrom("172.18.0.2:2", "198.51.100.7"), untrusted), ""},
		{"the last entry is the proxy's", FailureAddr(reqFrom("172.18.0.2:2", "203.0.113.1, 198.51.100.7"), off), ""},
		{"the last header's", FailureAddr(reqFrom("172.18.0.2:2", "203.0.113.1", "203.0.113.2, 198.51.100.7"), off), ""},
		{"another client", FailureAddr(reqFrom("172.18.0.2:2", "198.51.100.8"), off), "other"},
		{"no header", FailureAddr(reqFrom("172.18.0.2:2"), off), "172.18.0.2"},
		{"a header that cannot be read", FailureAddr(reqFrom("172.18.0.2:2", "not-an-address"), off), "172.18.0.2"},
		{"a trusted proxy: believed", FailureAddr(reqFrom("172.18.0.2:2", "198.51.100.7"), trusted), "198.51.100.7"},
		{"a client that is not the trusted proxy", FailureAddr(reqFrom("192.168.1.50:2", "198.51.100.7"), trusted), "other"},
	} {
		switch {
		case c.want == "" && c.got != a, c.want == "other" && (c.got == a || !standInRange.Contains(c.got)):
			t.Errorf("%s: %v (first was %v)", c.name, c.got, a)
		case c.want != "" && c.want != "other" && c.got != netip.MustParseAddr(c.want):
			t.Errorf("%s: %v, want %s", c.name, c.got, c.want)
		}
	}
	// Stand-ins of one connecting address share its /40; another's differ.
	same, _ := peerOf(addrKey(FailureAddr(reqFrom("172.18.0.2:2", "198.51.100.8"), off)))
	first, _ := peerOf(addrKey(a))
	other, _ := peerOf(addrKey(FailureAddr(reqFrom("192.168.1.50:2", "198.51.100.7"), off)))
	if same != first || other == first {
		t.Errorf("peers: %v %v %v", first, same, other)
	}
	if _, ok := peerOf(addrKey(netip.MustParseAddr("2001:db8::1"))); ok {
		t.Error("a real address taken for a stand-in")
	}
}

// AUTH8 in the limiter: a stand-in's failures refuse it, and its
// connecting address's passwords for those who were never heard.
func TestStandInCounts(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	l := New(DefaultConfig(), func() time.Time { return now })
	limit := l.Config().FailedLogins
	off := Proxy{}
	at := func(client string) netip.Addr { return FailureAddr(reqFrom("172.18.0.2:1", client), off) }
	phone, laptop, stranger := at("198.51.100.8"), at("198.51.100.7"), at("203.0.113.66")
	// The phone's token and the laptop's password were right before.
	if tk, _ := l.ReserveToken(phone); tk == nil {
		t.Fatal("phone")
	} else {
		tk.Right()
	}
	if pw, _, _ := l.ReservePassword(laptop, "admin"); pw == nil {
		t.Fatal("laptop")
	} else {
		pw.Right()
	}
	for range limit {
		tokenFailed(l, stranger)
		passwordFailed(l, stranger, "admin")
	}
	if ok, _ := tokenAllowed(l, stranger); ok {
		t.Error("the stranger's tokens are not refused")
	}
	if ok, _ := passwordAllowed(l, stranger, "admin"); ok {
		t.Error("the stranger's passwords are not refused")
	}
	for name, ok := range map[string]bool{
		"the phone's token":                 must(tokenAllowed(l, phone)),
		"the laptop's admin password":       must(passwordAllowed(l, laptop, "admin")),
		"a token from a client never seen":  must(tokenAllowed(l, at("192.0.2.44"))),
		"another name from a client unseen": must(passwordAllowed(l, at("192.0.2.45"), "ann")),
	} {
		if !ok {
			t.Errorf("%s: refused after a stranger's failures", name)
		}
	}
	// The admin from a place she never signed in from waits for the window:
	// the connecting address's count for that name is full.
	if ok, _ := passwordAllowed(l, at("192.0.2.46"), "admin"); ok {
		t.Error("a new client's admin password is checked although the address's count for admin is full")
	}
	// Rotating the claimed address gets no more password checks for a name.
	l2 := New(DefaultConfig(), func() time.Time { return now })
	checked := 0
	for i := range 3 * limit {
		if passwordFailed(l2, FailureAddr(reqFrom("203.0.113.9:1", fmt.Sprintf("198.51.100.%d", i+1)), off), "admin") {
			checked++
		}
	}
	if checked > limit {
		t.Errorf("rotating X-Forwarded-For: %d checks, limit %d", checked, limit)
	}
	// A stand-in heard behind one connecting address is not heard behind another.
	l3 := New(DefaultConfig(), func() time.Time { return now })
	for range limit {
		passwordFailed(l3, FailureAddr(reqFrom("192.168.1.50:1", "203.0.113.70"), off), "admin")
	}
	if pw, _, _ := l3.ReservePassword(FailureAddr(reqFrom("172.18.0.2:1", "198.51.100.7"), off), "admin"); pw != nil {
		pw.Right()
	}
	if ok, _ := passwordAllowed(l3, FailureAddr(reqFrom("192.168.1.50:1", "198.51.100.7"), off), "admin"); ok {
		t.Error("a client heard behind the proxy is heard from a LAN machine claiming its address")
	}
	// The window ends: everyone is heard again; Sweep forgets old stand-ins.
	now = now.Add(l.Config().FailedLoginWindow)
	if ok, _ := passwordAllowed(l, at("192.0.2.46"), "admin"); !ok {
		t.Error("after the window")
	}
	now = now.Add(KnownFor)
	l.Sweep()
	if len(l.heard) != 0 {
		t.Errorf("heard after KnownFor: %v", l.heard)
	}
}

func must(ok bool, _ time.Duration) bool { return ok }
