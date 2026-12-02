// SPDX-License-Identifier: AGPL-3.0-only

package settings

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strconv"
	"strings"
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

// SEC4 (CodeQL go/clear-text-logging at SetHSTS's log line). CodeQL takes
// every request header for a secret (Authorization and Cookie are among
// them, and only Header.Get of a named header clears one) and follows a
// trusted proxy's X-Forwarded-Host, through HSTSHostName, to the line that
// names the host "HTTPS only" was turned on for and the admin who did it.
// The host is the name the admin's browser asked for, over HTTPS (the
// handler's hstsHere): browsers put no user name, password, path or query
// in it, Go's server refuses a Host with any of / ? # @ or a control byte
// and a header value with a control byte, and HSTSHostName keeps no port.
// Whatever the text, it is one value of one record in both of Skirl's log
// formats: slog quotes it, so it cannot write a line of its own.
func TestSEC4_HSTSLogNamesOnlyTheHost(t *testing.T) {
	ctx := context.Background()
	now := time.Unix(1_800_000_000, 0)
	hostile := "evil.example\ntime=x level=ERROR msg=forged by=root"
	for _, format := range []string{"text", "json"} {
		var logged bytes.Buffer
		log := slog.New(slog.NewTextHandler(&logged, nil))
		if format == "json" {
			log = slog.New(slog.NewJSONHandler(&logged, nil))
		}
		st, ws := openStore(t)
		l, err := Load(ctx, st, ws, Overrides{}, log)
		if err != nil {
			t.Fatal(err)
		}
		logged.Reset()
		if err := l.SetHSTS(ctx, true, "Notify.Example.COM:8443", now, "admin"); err != nil {
			t.Fatal(err)
		}
		if err := l.SetHSTS(ctx, true, hostile, now, "admin"); err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimSuffix(logged.String(), "\n"), "\n")
		if len(lines) != 2 {
			t.Fatalf("%s: %d lines for two changes:\n%s", format, len(lines), logged.String())
		}
		for i, want := range []string{"notify.example.com", strings.ToLower(hostile)} {
			var host, by string
			if format == "json" {
				var rec struct{ Msg, Host, By string }
				if err := json.Unmarshal([]byte(lines[i]), &rec); err != nil || rec.Msg != "HTTPS only changed" {
					t.Fatalf("json line %d: %v %q", i, err, lines[i])
				}
				host, by = rec.Host, rec.By
			} else {
				_, rest, ok := strings.Cut(lines[i], ` msg="HTTPS only changed" on=true host=`)
				if !ok {
					t.Fatalf("text line %d: %q", i, lines[i])
				}
				q, ok := strings.CutSuffix(rest, " by=admin")
				if host, by = q, "admin"; !ok {
					by = ""
				}
				if strings.HasPrefix(q, `"`) { // a plain name is not quoted
					if host, err = strconv.Unquote(q); err != nil {
						t.Fatalf("text line %d: %v %q", i, err, lines[i])
					}
				}
			}
			if host != want || by != "admin" {
				t.Errorf("%s line %d: host %q by %q, want %q by admin: %q", format, i, host, by, want, lines[i])
			}
		}
	}
}
