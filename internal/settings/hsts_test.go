// SPDX-License-Identifier: AGPL-3.0-only

package settings

import (
	"context"
	"errors"
	"testing"
	"time"
)

// "HTTPS only" (SEC3, DEPLOY3): which names it may be on for, what each
// answer carries while on and after it is turned off, and that it survives
// a restart.
func TestHSTSNamesAndHeader(t *testing.T) {
	for host, want := range map[string]error{
		"notify.example.com": nil, "Notify.Example.COM.": nil, "notify.example.com:8443": nil, "skirl.home.example.net": nil,
		"192.168.1.10": ErrHSTSAddress, "192.168.1.10:443": ErrHSTSAddress, "[2001:db8::1]:443": ErrHSTSAddress, "[fd00::1]": ErrHSTSAddress,
		"localhost": ErrHSTSLocalName, "localhost:8080": ErrHSTSLocalName, "app.localhost": ErrHSTSLocalName, "skirl": ErrHSTSLocalName,
		"skirl.local": ErrHSTSLocalName, "skirl.lan": ErrHSTSLocalName, "skirl.home": ErrHSTSLocalName, "skirl.home.arpa": ErrHSTSLocalName,
		"skirl.internal": ErrHSTSLocalName, "nas.localdomain": ErrHSTSLocalName, "x.corp": ErrHSTSLocalName, "": ErrHSTSLocalName,
	} {
		if got := HSTSHostProblem(host); !errors.Is(got, want) {
			t.Errorf("%q: %v, want %v", host, got, want)
		}
	}

	ctx := context.Background()
	st, ws := openStore(t)
	l, err := Load(ctx, st, ws, Overrides{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_800_000_000, 0)
	if v := l.Get().HSTS.Header("notify.example.com", now); v != "" {
		t.Fatalf("never turned on: %q", v)
	}
	// Off when it was never on stores nothing: a proxy's own header stays
	// the only one.
	if err := l.SetHSTS(ctx, false, "notify.example.com", now, "admin"); err != nil {
		t.Fatal(err)
	}
	if v := l.Get().HSTS.Header("notify.example.com", now); v != "" || l.Get().HSTS.Host != "" {
		t.Fatalf("off, never on: %q %+v", v, l.Get().HSTS)
	}
	if err := l.SetHSTS(ctx, true, "skirl.local", now, "admin"); !errors.Is(err, ErrHSTSLocalName) {
		t.Fatalf("on at a local name: %v", err)
	}
	if err := l.SetHSTS(ctx, true, "Notify.Example.com:443", now, "admin"); err != nil {
		t.Fatal(err)
	}
	for host, want := range map[string]string{"notify.example.com": "max-age=31536000", "NOTIFY.example.com.:8443": "max-age=31536000",
		"other.example.com": "", "sub.notify.example.com": "", "example.com": ""} {
		if v := l.Get().HSTS.Header(host, now); v != want {
			t.Errorf("on, %s: %q, want %q", host, v, want)
		}
	}
	// It survives a restart.
	l2, err := Load(ctx, st, ws, Overrides{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if v := l2.Get().HSTS.Header("notify.example.com", now.Add(400*24*time.Hour)); v != "max-age=31536000" {
		t.Fatalf("after a restart: %q", v)
	}
	// Off: max-age=0 for a year, so every browser that kept it forgets
	// it at its next visit; then nothing.
	off := now.Add(time.Hour)
	if err := l2.SetHSTS(ctx, false, "anything", off, "admin"); err != nil {
		t.Fatal(err)
	}
	for at, want := range map[time.Duration]string{0: "max-age=0", 364 * 24 * time.Hour: "max-age=0", HSTSMaxAge: ""} {
		if v := l2.Get().HSTS.Header("notify.example.com", off.Add(at)); v != want {
			t.Errorf("%v after it was turned off: %q, want %q", at, v, want)
		}
	}
}
