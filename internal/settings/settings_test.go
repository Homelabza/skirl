// SPDX-License-Identifier: AGPL-3.0-only

package settings

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/homelabza/skirl/internal/ratelimit"
	"github.com/homelabza/skirl/internal/store"
)

func openStore(t *testing.T) (*store.SQLite, int64) {
	t.Helper()
	st, err := store.OpenSQLite(context.Background(), filepath.Join(t.TempDir(), "skirl.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ws, err := st.DefaultWorkspace(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return st, ws.ID
}

func TestDefaultsAndPersistence(t *testing.T) {
	ctx := context.Background()
	st, ws := openStore(t)
	l, err := Load(ctx, st, ws, Overrides{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	v := l.Get()
	if v.BaseURL != "" || v.ProxyEnabled || !slices.Equal(v.ProxyTrusted, ratelimit.DefaultTrusted()) || v.CompletedAt != 0 || v.Skipped != nil {
		t.Fatalf("defaults %+v", v)
	}
	if l.Locked() != (Locks{}) {
		t.Fatalf("locked %+v", l.Locked())
	}
	if _, err := l.SetBaseURL(ctx, "HTTPS://Notify.Example.com/", "admin"); err != nil {
		t.Fatal(err)
	}
	if err := l.SetProxy(ctx, true, []string{"10.0.0.0/8", "172.18.0.5", "10.0.0.0/8"}, false, "admin"); err != nil {
		t.Fatal(err)
	}
	if err := l.Skip(ctx, "stream", "admin"); err != nil {
		t.Fatal(err)
	}
	_ = l.Skip(ctx, "stream", "admin") // once only
	if err := l.Complete(ctx, 1_795_600_000, "admin"); err != nil {
		t.Fatal(err)
	}
	check := func(v *Values) {
		t.Helper()
		if v.BaseURL != "https://notify.example.com" || !v.ProxyEnabled || FormatPrefixes(v.ProxyTrusted) != "10.0.0.0/8,172.18.0.5" ||
			v.CompletedAt != 1_795_600_000 || !slices.Equal(v.Skipped, []string{"stream"}) {
			t.Fatalf("values %+v", v)
		}
	}
	check(l.Get())
	// A restart reads the same back.
	again, err := Load(ctx, st, ws, Overrides{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	check(again.Get())
}

func TestOverridesWinAndLock(t *testing.T) {
	ctx := context.Background()
	st, ws := openStore(t)
	stored, _ := Load(ctx, st, ws, Overrides{}, nil)
	if _, err := stored.SetBaseURL(ctx, "https://stored.example", "admin"); err != nil {
		t.Fatal(err)
	}
	if err := stored.SetProxy(ctx, false, []string{"10.0.0.0/8"}, false, "admin"); err != nil {
		t.Fatal(err)
	}

	on := true
	flag, _ := url.Parse("https://flag.example:8443")
	l, err := Load(ctx, st, ws, Overrides{BaseURL: flag, ProxyEnabled: &on,
		ProxyTrusted: []netip.Prefix{netip.MustParsePrefix("192.168.1.0/24")}, ProxyTrustedSet: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	v := l.Get()
	if v.BaseURL != "https://flag.example:8443" || !v.ProxyEnabled || FormatPrefixes(v.ProxyTrusted) != "192.168.1.0/24" {
		t.Fatalf("flags lose: %+v", v)
	}
	if l.Locked() != (Locks{BaseURL: true, ProxyEnabled: true, ProxyTrusted: true}) {
		t.Fatalf("locked %+v", l.Locked())
	}
	if _, err := l.SetBaseURL(ctx, "https://other.example", "admin"); !errors.Is(err, ErrLocked) {
		t.Fatalf("base URL changed while locked: %v", err)
	}
	if err := l.SetProxy(ctx, false, []string{"192.168.1.0/24"}, false, "admin"); !errors.Is(err, ErrLocked) {
		t.Fatalf("proxy mode changed while locked: %v", err)
	}
	if err := l.SetProxy(ctx, true, []string{"10.0.0.0/8"}, false, "admin"); !errors.Is(err, ErrLocked) {
		t.Fatalf("trusted list changed while locked: %v", err)
	}
	// Sending the locked values unchanged is fine, and stores nothing.
	if err := l.SetProxy(ctx, true, []string{"192.168.1.0/24"}, false, "admin"); err != nil {
		t.Fatal(err)
	}
	rows, _ := st.Settings(ctx, ws, "proxy.")
	if rows[KeyProxyEnabled] != "false" || rows[KeyProxyTrusted] != "10.0.0.0/8" {
		t.Fatalf("a locked value was stored: %v", rows)
	}

	// Only --behind-proxy given: the list is the stored one, and editable.
	l2, _ := Load(ctx, st, ws, Overrides{ProxyEnabled: &on}, nil)
	if v := l2.Get(); !v.ProxyEnabled || FormatPrefixes(v.ProxyTrusted) != "10.0.0.0/8" || v.BaseURL != "https://stored.example" {
		t.Fatalf("partial override %+v", v)
	}
	if err := l2.SetProxy(ctx, true, []string{"10.1.0.0/16"}, false, "admin"); err != nil {
		t.Fatal(err)
	}
	if v := l2.Get(); FormatPrefixes(v.ProxyTrusted) != "10.1.0.0/16" {
		t.Fatalf("list not changed: %+v", v)
	}
}

func TestChangesAreLiveAndLogged(t *testing.T) {
	ctx := context.Background()
	var logs bytes.Buffer
	l, _ := Load(ctx, nil, 1, Overrides{}, slog.New(slog.NewTextHandler(&logs, nil)))
	before := l.Get()
	if err := l.SetProxy(ctx, true, []string{"127.0.0.1"}, false, "alice"); err != nil {
		t.Fatal(err)
	}
	after := l.Get()
	if before.ProxyEnabled || !after.ProxyEnabled || !after.Proxy().Enabled || FormatPrefixes(after.Proxy().Trusted) != "127.0.0.1" {
		t.Fatalf("before %+v after %+v", before, after)
	}
	if !strings.Contains(logs.String(), "proxy settings changed") || !strings.Contains(logs.String(), "by=alice") {
		t.Fatalf("log: %s", logs.String())
	}
}

func TestPublicTrustedNeedsConfirmation(t *testing.T) {
	ctx := context.Background()
	l, _ := Load(ctx, nil, 1, Overrides{}, nil)
	for _, list := range [][]string{{"203.0.113.9"}, {"0.0.0.0/0"}, {"10.0.0.0/8", "2001:db8::/32"}, {"172.0.0.0/8"}} {
		if err := l.SetProxy(ctx, true, list, false, "admin"); !errors.Is(err, ErrPublicProxy) {
			t.Errorf("%v: %v", list, err)
		}
		if err := l.SetProxy(ctx, false, list, false, "admin"); err != nil {
			t.Errorf("%v with proxy mode off: %v", list, err)
		}
		if err := l.SetProxy(ctx, true, list, true, "admin"); err != nil {
			t.Errorf("%v confirmed: %v", list, err)
		}
	}
	for _, list := range [][]string{{"127.0.0.1"}, {"::1"}, {"10.2.0.0/16"}, {"172.20.0.0/16"}, {"192.168.0.10"}, {"fd00::/8"}} {
		if err := l.SetProxy(ctx, true, list, false, "admin"); err != nil {
			t.Errorf("%v: %v", list, err)
		}
	}
}

func TestValidation(t *testing.T) {
	for _, bad := range []string{"", "notify.example.com", "ftp://x", "https://", "https://user:pw@x.example", "https://x.example/skirl",
		"https://x.example/?a=1", "https://x.example/#f", "https://x.example:0", "https://x.example:99999", "javascript:alert(1)",
		"https://" + strings.Repeat("a", 2050)} {
		if _, err := ParseBaseURL(bad); !errors.Is(err, ErrBaseURL) {
			t.Errorf("%q accepted", bad)
		}
	}
	for in, want := range map[string]string{
		"https://notify.example.com":  "https://notify.example.com",
		" http://10.0.0.5:8080/ ":     "http://10.0.0.5:8080",
		"https://[2001:db8::1]:8443/": "https://[2001:db8::1]:8443",
	} {
		if got, err := ParseBaseURL(in); err != nil || got != want {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	for _, bad := range [][]string{{""}, {"x"}, {"10.0.0.0/33"}, {"10.0.0.1,10.0.0.2"}, slices.Repeat([]string{"10.0.0.1"}, MaxTrusted+1)} {
		if _, err := ParseTrusted(bad); !errors.Is(err, ErrTrusted) {
			t.Errorf("%v accepted", bad)
		}
	}
	if p, err := ParseTrusted([]string{"10.0.0.9/8", "::ffff:192.168.1.1"}); err != nil || FormatPrefixes(p) != "10.0.0.0/8,192.168.1.1" {
		t.Errorf("%v %v", p, err)
	}
}
