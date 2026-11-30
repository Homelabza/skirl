// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"runtime"
	"strings"
	"testing"

	"github.com/homelabza/skirl/internal/server"

	"github.com/homelabza/skirl/internal/store"
)

func env(kv map[string]string) func(string) string {
	return func(k string) string { return kv[k] }
}

func TestParseServeFlagsDefaults(t *testing.T) {
	opts, err := parseServeFlags(nil, env(nil), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	c := opts.cfg
	if c.Listen != ":8080" || c.DataDir != "./data" || c.DatabaseURL != "" || c.BaseURL != nil ||
		c.Mode != server.ModeSelfHosted || c.DevWeb != nil || opts.logFormat != "text" ||
		c.BehindProxy || c.NoRateLimit || c.SetupToken != "" || len(c.TrustedProxies) != 2 ||
		c.BehindProxySet || c.TrustedProxiesSet {
		t.Fatalf("unexpected defaults: %+v, log format %q", c, opts.logFormat)
	}
}

// A setting given as a flag or in the environment is marked as given:
// it then wins over the stored one and is locked in the web app.
// docs/specs/T1a.md, section 4: the web app names where a locked setting
// was given, the flag or the environment variable.
func TestParseServeFlagsSaysWhereSettingsWereGiven(t *testing.T) {
	opts, err := parseServeFlags([]string{"--behind-proxy"},
		env(map[string]string{"SKIRL_BASE_URL": "https://notify.example.com", "SKIRL_TRUSTED_PROXIES": "10.0.0.0/8", "SKIRL_BEHIND_PROXY": "false"}), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"base_url": "SKIRL_BASE_URL", "proxy_enabled": "--behind-proxy", "proxy_trusted": "SKIRL_TRUSTED_PROXIES"}
	if fmt.Sprint(opts.cfg.LockedBy) != fmt.Sprint(want) {
		t.Fatalf("LockedBy %v, want %v", opts.cfg.LockedBy, want)
	}
	opts, _ = parseServeFlags([]string{"--base-url", "https://notify.example.com"}, env(nil), io.Discard)
	if fmt.Sprint(opts.cfg.LockedBy) != fmt.Sprint(map[string]string{"base_url": "--base-url"}) {
		t.Fatalf("flag only: %v", opts.cfg.LockedBy)
	}
}

func TestParseServeFlagsMarksGivenSettings(t *testing.T) {
	for _, c := range []struct {
		name  string
		args  []string
		env   map[string]string
		proxy bool
		list  bool
	}{
		{"flags", []string{"--behind-proxy=false", "--trusted-proxies", "10.0.0.0/8"}, nil, true, true},
		{"environment", nil, map[string]string{"SKIRL_BEHIND_PROXY": "true"}, true, false},
		{"default value written out", []string{"--trusted-proxies", defaultTrustedProxies}, nil, false, true},
		{"neither", []string{"--listen", ":9000"}, nil, false, false},
	} {
		opts, err := parseServeFlags(c.args, env(c.env), io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		if opts.cfg.BehindProxySet != c.proxy || opts.cfg.TrustedProxiesSet != c.list {
			t.Errorf("%s: behind-proxy given %v, trusted-proxies given %v", c.name, opts.cfg.BehindProxySet, opts.cfg.TrustedProxiesSet)
		}
	}
	opts, err := parseServeFlags([]string{"--base-url", "HTTPS://Notify.Example.com/"}, env(nil), io.Discard)
	if err != nil || opts.cfg.BaseURL.String() != "https://notify.example.com" {
		t.Fatalf("base URL %v %v", opts.cfg.BaseURL, err)
	}
	for _, bad := range []string{"https://notify.example.com/skirl", "notify.example.com", "https://u:p@x.example"} {
		if _, err := parseServeFlags([]string{"--base-url", bad}, env(nil), io.Discard); err == nil || !strings.Contains(err.Error(), "--base-url") {
			t.Errorf("--base-url %q: %v", bad, err)
		}
	}
}

func TestParseServeFlagsAccess(t *testing.T) {
	opts, err := parseServeFlags([]string{"--behind-proxy", "--trusted-proxies", "10.9.0.0/16, 203.0.113.7"},
		env(map[string]string{"SKIRL_NO_RATE_LIMIT": "true", "SKIRL_SETUP_TOKEN": "let-me-in"}), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	c := opts.cfg
	if !c.BehindProxy || !c.NoRateLimit || c.SetupToken != "let-me-in" || len(c.TrustedProxies) != 2 ||
		c.TrustedProxies[1].String() != "203.0.113.7/32" || !c.BehindProxySet || !c.TrustedProxiesSet {
		t.Fatalf("%+v", c)
	}
	if _, err := parseServeFlags([]string{"--trusted-proxies", "not-an-address"}, env(nil), io.Discard); err == nil ||
		!strings.Contains(err.Error(), "--trusted-proxies") {
		t.Fatalf("bad --trusted-proxies: %v", err)
	}
	if _, err := parseServeFlags([]string{"--setup-token", "x"}, env(nil), io.Discard); err == nil {
		t.Fatal("the setup token must not be a flag (it would show in process listings)")
	}
}

func TestParseServeFlagsFromEnv(t *testing.T) {
	opts, err := parseServeFlags(nil, env(map[string]string{
		"SKIRL_LISTEN":       "127.0.0.1:9000",
		"SKIRL_DATA_DIR":     "/var/lib/skirl",
		"SKIRL_DATABASE_URL": "postgres://u:p@db/skirl",
		"SKIRL_BASE_URL":     "https://notify.example.com",
		"SKIRL_MODE":         "cloud",
		"SKIRL_LOG_FORMAT":   "json",
		"SKIRL_DEV_WEB":      "http://localhost:5173",
	}), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	c := opts.cfg
	if c.Listen != "127.0.0.1:9000" || c.DataDir != "/var/lib/skirl" || c.DatabaseURL != "postgres://u:p@db/skirl" ||
		c.BaseURL.String() != "https://notify.example.com" || c.Mode != server.ModeCloud ||
		c.DevWeb.String() != "http://localhost:5173" || opts.logFormat != "json" {
		t.Fatalf("env not applied: %+v, log format %q", c, opts.logFormat)
	}
}

func TestParseServeFlagsFlagBeatsEnv(t *testing.T) {
	opts, err := parseServeFlags(
		[]string{"--listen=:9999", "--data-dir", "/flag"},
		env(map[string]string{"SKIRL_LISTEN": ":1111", "SKIRL_DATA_DIR": "/env", "SKIRL_MODE": "cloud"}),
		io.Discard,
	)
	if err != nil {
		t.Fatal(err)
	}
	if opts.cfg.Listen != ":9999" || opts.cfg.DataDir != "/flag" {
		t.Errorf("flags did not win: listen %q data dir %q", opts.cfg.Listen, opts.cfg.DataDir)
	}
	if opts.cfg.Mode != server.ModeCloud {
		t.Errorf("env for an unset flag was not applied: mode %q", opts.cfg.Mode)
	}
}

func TestParseServeFlagsRejects(t *testing.T) {
	tests := []struct {
		name string
		args []string
		env  map[string]string
		want string
	}{
		{"unknown flag", []string{"--nope"}, nil, "nope"},
		{"positional arg", []string{"extra"}, nil, "unexpected argument"},
		{"listen without port", []string{"--listen=8080"}, nil, "--listen"},
		{"empty data dir", []string{"--data-dir="}, nil, "--data-dir"},
		{"bad mode", []string{"--mode=hosted"}, nil, "--mode"},
		{"bad mode from env", nil, map[string]string{"SKIRL_MODE": "hosted"}, "--mode"},
		{"bad log format", []string{"--log-format=xml"}, nil, "--log-format"},
		{"relative base url", []string{"--base-url=notify.example.com"}, nil, "--base-url"},
		{"base url wrong scheme", []string{"--base-url=ftp://example.com"}, nil, "--base-url"},
		{"dev web without host", []string{"--dev-web=http://"}, nil, "--dev-web"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parseServeFlags(tt.args, env(tt.env), io.Discard)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want one mentioning %q", err, tt.want)
			}
		})
	}
}

func TestServeHelp(t *testing.T) {
	var out bytes.Buffer
	_, err := parseServeFlags([]string{"-h"}, env(nil), &out)
	if !errors.Is(err, flag.ErrHelp) {
		t.Fatalf("err = %v, want flag.ErrHelp", err)
	}
	for _, want := range []string{"-listen", "SKIRL_LISTEN", "-data-dir", "SKIRL_DATA_DIR", "-database-url",
		"-base-url", "-mode", "-log-format", "-dev-web", "SKIRL_DEV_WEB"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("help lacks %q:\n%s", want, out.String())
		}
	}
}

func TestRunCommands(t *testing.T) {
	tests := []struct {
		args   []string
		code   int
		stdout string
		stderr string
	}{
		{nil, 2, "", "Usage:"},
		{[]string{"help"}, 0, "Usage:", ""},
		{[]string{"bogus"}, 2, "", `unknown command "bogus"`},
		{[]string{"version", "extra"}, 2, "", "unexpected argument"},
		{[]string{"serve", "--mode=nope"}, 2, "", "skirl serve: --mode"},
	}
	for _, tt := range tests {
		var stdout, stderr bytes.Buffer
		code := run(tt.args, strings.NewReader(""), &stdout, &stderr, env(nil))
		if code != tt.code || !strings.Contains(stdout.String(), tt.stdout) || !strings.Contains(stderr.String(), tt.stderr) {
			t.Errorf("run(%q) = %d\nstdout: %s\nstderr: %s", tt.args, code, stdout.String(), stderr.String())
		}
	}
}

func TestVersion(t *testing.T) {
	oldV, oldC, oldD := version, commit, date
	defer func() { version, commit, date = oldV, oldC, oldD }()
	version, commit, date = "0.1.0", "abc1234", "2026-11-24T12:00:00Z"

	var out bytes.Buffer
	if code := run([]string{"version"}, strings.NewReader(""), &out, io.Discard, env(nil)); code != 0 {
		t.Fatalf("exit %d", code)
	}
	want := fmt.Sprintf("skirl 0.1.0\ncommit abc1234\nbuilt  2026-11-24T12:00:00Z\ngo     %s\nschema %d\n", runtime.Version(), store.SchemaVersion())
	if out.String() != want {
		t.Fatalf("got %q, want %q", out.String(), want)
	}
}

func TestVersionWithoutLdflags(t *testing.T) {
	oldV, oldC, oldD := version, commit, date
	defer func() { version, commit, date = oldV, oldC, oldD }()
	version, commit, date = "dev", "", ""

	b := buildInfo()
	if b.Version != "dev" || b.Commit == "" || b.Date == "" {
		t.Fatalf("buildInfo() = %+v; commit and date must never be empty", b)
	}
}
