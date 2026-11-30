// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestCheckEndpoint(t *testing.T) {
	for _, ok := range []string{
		"https://fcm.googleapis.com/fcm/send/abc:def",
		"https://android.googleapis.com/gcm/send/abc",
		"https://updates.push.services.mozilla.com/wpush/v2/gAAAA",
		"https://wns2-par02p.notify.windows.com/w/?token=abc",
		"https://web.push.apple.com/QGuQyavXutnMH",
		"https://api.push.apple.com/3/device/abc",
		"https://FCM.googleapis.com:443/fcm/send/x",
	} {
		if _, err := CheckEndpoint(ok); err != nil {
			t.Errorf("%s refused: %v", ok, err)
		}
	}
	for _, c := range []struct{ url, want string }{
		{"http://fcm.googleapis.com/fcm/send/x", `must use https, not "http"`},
		{"https://127.0.0.1/", `host "127.0.0.1" is not a known push service`},
		{"https://example.com/push", `host "example.com" is not a known push service`},
		{"https://fcm.googleapis.com.evil.example/x", `host "fcm.googleapis.com.evil.example"`},
		{"https://evil-fcm.googleapis.com/x", `host "evil-fcm.googleapis.com"`},
		{"https://push.apple.com/x", `host "push.apple.com"`},
		{"https://push.apple.com.evil.example/x", `host "push.apple.com.evil.example"`},
		{"https://fcm.googleapis.com./x", `host "fcm.googleapis.com."`},
		{"https://user:pass@fcm.googleapis.com/x", "user name or password"},
		{"https://fcm.googleapis.com:8443/x", "default port, not 8443"},
		{"https://[::1]/x", `host "::1"`},
		{"https://localhost/x", `host "localhost"`},
		{"fcm.googleapis.com/fcm", "not a URL"},
		{"https://fcm.googleapis.com/" + strings.Repeat("x", 2100), "too long"},
	} {
		_, err := CheckEndpoint(c.url)
		var ee *EndpointError
		if !errors.As(err, &ee) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%.60s: %v, want an error containing %q", c.url, err, c.want)
		}
	}
}

func TestCheckKeys(t *testing.T) {
	priv, _ := ecdh.P256().GenerateKey(rand.Reader)
	pub := priv.PublicKey().Bytes()
	auth := make([]byte, 16)
	enc := base64.RawURLEncoding.EncodeToString
	if _, err := CheckKeys(enc(pub), enc(auth)); err != nil {
		t.Fatalf("valid keys: %v", err)
	}
	// Padded and standard base64 are fine too.
	if _, err := CheckKeys(base64.URLEncoding.EncodeToString(pub), base64.StdEncoding.EncodeToString(auth)); err != nil {
		t.Fatalf("padded keys: %v", err)
	}
	offCurve := append([]byte{}, pub...)
	offCurve[64] ^= 1
	compressed := append([]byte{2}, pub[1:33]...)
	for name, k := range map[string][2]string{
		"64-byte point":    {enc(pub[:64]), enc(auth)},
		"compressed point": {enc(compressed), enc(auth)},
		"not on the curve": {enc(offCurve), enc(auth)},
		"15-byte auth":     {enc(pub), enc(auth[:15])},
		"17-byte auth":     {enc(pub), enc(append(auth, 0))},
		"not base64":       {"!!!", enc(auth)},
		"empty":            {"", ""},
	} {
		if _, err := CheckKeys(k[0], k[1]); !errors.Is(err, ErrKeys) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestBlockedAddresses(t *testing.T) {
	for _, s := range []string{"127.0.0.1", "127.1.2.3", "::1", "10.0.0.1", "172.16.0.1", "192.168.1.1", "169.254.169.254",
		"fe80::1", "fc00::1", "0.0.0.0", "::", "::ffff:127.0.0.1", "::ffff:10.1.1.1", "224.0.0.1", "ff02::1"} {
		if blockedAddr(netip.MustParseAddr(s)) == nil {
			t.Errorf("%s allowed", s)
		}
	}
	for _, s := range []string{"142.250.180.10", "2a00:1450:4001:80b::200a", "17.57.144.10"} {
		if err := blockedAddr(netip.MustParseAddr(s)); err != nil {
			t.Errorf("%s refused: %v", s, err)
		}
	}
}

// The client checks the address it actually dials, follows no redirect
// and so cannot be turned against the local network.
func TestClientDialCheck(t *testing.T) {
	srv := httptest.NewServer(http.RedirectHandler("https://fcm.googleapis.com/", http.StatusFound))
	defer srv.Close()
	client := newClient(blockedAddr)
	for _, target := range []string{srv.URL, strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)} {
		req, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, target, nil)
		resp, err := client.Do(req)
		if err == nil {
			_ = resp.Body.Close()
			t.Fatalf("%s: dialled a loopback address", target)
		}
		if !strings.Contains(err.Error(), "not a public address") {
			t.Fatalf("%s: %v", target, err)
		}
	}
	// With the check replaced (as tests do), redirects are still not followed.
	open := newClient(func(netip.Addr) error { return nil })
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, srv.URL, nil)
	resp, err := open.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("redirect followed: %d", resp.StatusCode)
	}
	if open.Timeout != sendTimeout {
		t.Fatalf("timeout %s", open.Timeout)
	}
}
