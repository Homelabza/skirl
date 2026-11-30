// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"bytes"
	"context"
	"log/slog"
	"net/netip"
	"strings"
	"testing"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/server"
	"github.com/homelabza/skirl/internal/store"
)

type cliRun struct {
	code           int
	stdout, stderr string
}

func skirlCLI(t *testing.T, dataDir, stdin string, args ...string) cliRun {
	t.Helper()
	var out, errb bytes.Buffer
	getenv := func(k string) string {
		if k == "SKIRL_DATA_DIR" {
			return dataDir
		}
		return ""
	}
	code := run(args, strings.NewReader(stdin), &out, &errb, getenv)
	return cliRun{code, out.String(), errb.String()}
}

func (r cliRun) ok(t *testing.T) cliRun {
	t.Helper()
	if r.code != 0 {
		t.Fatalf("exit %d\nstdout: %s\nstderr: %s", r.code, r.stdout, r.stderr)
	}
	return r
}

func openData(t *testing.T, dir string) (store.Store, int64) {
	t.Helper()
	st, ws, err := server.OpenDataDir(context.Background(), dir, "test", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st, ws.ID
}

func TestUserCommands(t *testing.T) {
	dir := t.TempDir()
	r := skirlCLI(t, dir, "ops-password\n", "user", "add", "--admin", "Ops", "--password-stdin").ok(t)
	if r.stdout != "user ops added (admin)\n" || strings.Contains(r.stdout+r.stderr, "ops-password") {
		t.Fatalf("add: %+v", r)
	}
	skirlCLI(t, dir, "ann-password\r\n", "user", "add", "ann", "--password-stdin").ok(t)
	if r := skirlCLI(t, dir, "ann-password\n", "user", "add", "ann", "--password-stdin"); r.code != 1 || !strings.Contains(r.stderr, "already exists") {
		t.Fatalf("duplicate: %+v", r)
	}
	if r := skirlCLI(t, dir, "short\n", "user", "add", "bob", "--password-stdin"); r.code != 1 || !strings.Contains(r.stderr, "8 to 1024") {
		t.Fatalf("short password: %+v", r)
	}
	if r := skirlCLI(t, dir, "", "user", "add", "bob"); r.code != 2 || !strings.Contains(r.stderr, "--password-stdin") {
		t.Fatalf("no terminal: %+v", r)
	}
	if r := skirlCLI(t, dir, "", "user", "add", "Bad Name", "--password-stdin"); r.code != 1 || !strings.Contains(r.stderr, "invalid username") {
		t.Fatalf("bad name: %+v", r)
	}

	list := skirlCLI(t, dir, "", "user", "list").ok(t).stdout
	if !strings.Contains(list, "USERNAME") || !strings.Contains(list, "ann ") || !strings.Contains(list, "ops ") || !strings.Contains(list, "admin") {
		t.Fatalf("list:\n%s", list)
	}

	st, ws := openData(t, dir)
	svc := auth.NewService(auth.Config{Store: st, WorkspaceID: ws})
	ctx := context.Background()
	if _, err := svc.Login(ctx, "ann", "ann-password", addrNone); err != nil {
		t.Fatalf("ann's stdin password (CRLF trimmed): %v", err)
	}
	skirlCLI(t, dir, "new-ann-password\n", "user", "passwd", "ann", "--password-stdin").ok(t)
	if _, err := svc.Login(ctx, "ann", "new-ann-password", addrNone); err != nil {
		t.Fatal(err)
	}

	skirlCLI(t, dir, "", "user", "disable", "ann").ok(t)
	if _, err := svc.Login(ctx, "ann", "new-ann-password", addrNone); err == nil {
		t.Fatal("disabled user signed in")
	}
	if !strings.Contains(skirlCLI(t, dir, "", "user", "list").stdout, "disabled") {
		t.Fatal("list does not show the disabled user")
	}
	skirlCLI(t, dir, "", "user", "enable", "ann").ok(t)
	if r := skirlCLI(t, dir, "", "user", "disable", "ops"); r.code != 1 || !strings.Contains(r.stderr, "last active admin") {
		t.Fatalf("disable last admin: %+v", r)
	}
	if r := skirlCLI(t, dir, "", "user", "delete", "ops"); r.code != 1 || !strings.Contains(r.stderr, "last active admin") {
		t.Fatalf("delete last admin: %+v", r)
	}
	skirlCLI(t, dir, "", "user", "delete", "ann").ok(t)
	if r := skirlCLI(t, dir, "", "user", "delete", "ann"); r.code != 1 || !strings.Contains(r.stderr, `no user "ann"`) {
		t.Fatalf("delete twice: %+v", r)
	}
}

func TestTokenAndTopicCommands(t *testing.T) {
	dir := t.TempDir()
	skirlCLI(t, dir, "ops-password\n", "user", "add", "--admin", "ops", "--password-stdin").ok(t)
	st, ws := openData(t, dir)
	ctx := context.Background()
	if _, _, err := st.CreateTopic(ctx, store.Topic{WorkspaceID: ws, Name: "t", CreatedAt: 1}, 0); err != nil {
		t.Fatal(err)
	}

	// Positional first, flags after, as in the spec's example.
	r := skirlCLI(t, dir, "", "token", "create", "ops", "--name", "ci", "--topic", "t", "--publish").ok(t)
	tok := strings.TrimSpace(r.stdout)
	if !auth.LooksLikeToken(tok) || r.stdout != tok+"\n" || r.stderr != "" {
		t.Fatalf("token create printed %q / %q", r.stdout, r.stderr)
	}
	got, _, err := st.TokenByHash(ctx, auth.HashToken(tok))
	if err != nil || got.ScopeTopic != "t" || got.CanRead || !got.CanPublish || got.Name != "ci" || got.ExpiresAt != 0 {
		t.Fatalf("stored %+v %v", got, err)
	}
	if r := skirlCLI(t, dir, "", "token", "create", "ops", "--name", "x"); r.code != 2 || r.stdout != "" {
		t.Fatalf("no rights: %+v", r)
	}
	if r := skirlCLI(t, dir, "", "token", "create", "ops", "--read"); r.code != 2 {
		t.Fatalf("no name: %+v", r)
	}
	if r := skirlCLI(t, dir, "", "token", "create", "ops", "--name", "x", "--read", "--topic", "nope"); r.code != 1 || !strings.Contains(r.stderr, "no topic") {
		t.Fatalf("missing topic: %+v", r)
	}
	r = skirlCLI(t, dir, "", "token", "create", "ops", "--name", "short-lived", "--read", "--expires", "2d").ok(t)
	if got, _, _ := st.TokenByHash(ctx, auth.HashToken(strings.TrimSpace(r.stdout))); got.ExpiresAt == 0 {
		t.Fatal("--expires ignored")
	}
	// As people write it too (RC1, the review of PR 31, item 4).
	r = skirlCLI(t, dir, "", "token", "create", "ops", "--name", "half-a-day", "--publish", "--expires", "12 hours").ok(t)
	if got, _, _ := st.TokenByHash(ctx, auth.HashToken(strings.TrimSpace(r.stdout))); got.ExpiresAt == 0 || got.ExpiresAt-got.CreatedAt != 12*3600 {
		t.Fatalf("--expires '12 hours': %+v", got)
	}
	if r := skirlCLI(t, dir, "", "token", "create", "ops", "--name", "x", "--publish", "--expires", "12"); r.code != 1 || !strings.Contains(r.stderr, "12 hours or 30 days") {
		t.Fatalf("--expires without a unit: %+v", r)
	}

	list := skirlCLI(t, dir, "", "token", "list", "ops").ok(t).stdout
	if strings.Contains(list, tok) || !strings.Contains(list, "tk_••••••••"+tok[28:]) || !strings.Contains(list, "publish") || !strings.Contains(list, "short-lived") {
		t.Fatalf("token list:\n%s", list)
	}
	skirlCLI(t, dir, "", "token", "revoke", "1").ok(t)
	if !strings.Contains(skirlCLI(t, dir, "", "token", "list").stdout, "revoked") {
		t.Fatal("revoked token not shown as revoked")
	}
	if r := skirlCLI(t, dir, "", "token", "revoke", "abc"); r.code != 2 {
		t.Fatalf("bad id: %+v", r)
	}

	skirlCLI(t, dir, "", "topic", "set", "t", "--visibility", "public_read", "--retention-days", "7").ok(t)
	if tp, _ := st.TopicByName(ctx, ws, "t"); tp.Visibility != "public_read" || tp.RetentionDays != 7 {
		t.Fatalf("topic set: %+v", tp)
	}
	if r := skirlCLI(t, dir, "", "topic", "set", "t", "--visibility", "everyone"); r.code != 1 {
		t.Fatalf("bad visibility: %+v", r)
	}
	if r := skirlCLI(t, dir, "", "topic", "set", "t"); r.code != 2 {
		t.Fatalf("nothing to set: %+v", r)
	}
	if !strings.Contains(skirlCLI(t, dir, "", "topic", "list").ok(t).stdout, "public_read") {
		t.Fatal("topic list")
	}

	skirlCLI(t, dir, "ann-password\n", "user", "add", "ann", "--password-stdin").ok(t)
	if r := skirlCLI(t, dir, "", "topic", "grant", "t", "ann"); r.code != 2 {
		t.Fatalf("grant without rights: %+v", r)
	}
	skirlCLI(t, dir, "", "topic", "grant", "t", "ann", "--read").ok(t)
	ann, _ := st.UserByName(ctx, ws, "ann")
	if _, g, _ := st.TopicForUser(ctx, ws, "t", ann.ID); !g.CanRead || g.CanPublish {
		t.Fatalf("grant: %+v", g)
	}
	skirlCLI(t, dir, "", "topic", "revoke", "t", "ann").ok(t)
	if r := skirlCLI(t, dir, "", "topic", "revoke", "t", "ann"); r.code != 1 {
		t.Fatalf("revoke twice: %+v", r)
	}
	// SEC3 AUTHZ5: revoking the member who made a topic takes it from them.
	if _, _, err := st.CreateTopic(ctx, store.Topic{WorkspaceID: ws, Name: "anns", CreatedAt: 1}, ann.ID); err != nil {
		t.Fatal(err)
	}
	if r := skirlCLI(t, dir, "", "topic", "revoke", "anns", "ann").ok(t); !strings.Contains(r.stdout, "no longer runs it") {
		t.Fatalf("revoke the creator: %+v", r)
	}
	if tp, _ := st.TopicByName(ctx, ws, "anns"); tp.RunBy != 0 || tp.CreatedBy != ann.ID {
		t.Fatalf("the creator still runs the topic: %+v", tp)
	}
}

func TestAdminUsage(t *testing.T) {
	if r := skirlCLI(t, t.TempDir(), "", "user"); r.code != 2 || !strings.Contains(r.stderr, "skirl token create") {
		t.Fatalf("bare user: %+v", r)
	}
	if r := skirlCLI(t, t.TempDir(), "", "user", "help"); r.code != 0 {
		t.Fatalf("help: %+v", r)
	}
	if r := skirlCLI(t, t.TempDir(), "", "user", "rename", "x"); r.code != 2 || !strings.Contains(r.stderr, "unknown command") {
		t.Fatalf("unknown: %+v", r)
	}
	if r := skirlCLI(t, t.TempDir(), "", "user", "list", "--bogus"); r.code != 2 {
		t.Fatalf("bad flag: %+v", r)
	}
}

// addrNone is a client address for Login calls in tests; the CLI's service
// has no failure limiter, so any address does.
var addrNone = netip.MustParseAddr("127.0.0.1")

func TestTokenCapInCLI(t *testing.T) {
	dir := t.TempDir()
	skirlCLI(t, dir, "ops-password\n", "user", "add", "--admin", "ops", "--password-stdin").ok(t)
	st, ws := openData(t, dir)
	svc := auth.NewService(auth.Config{Store: st, WorkspaceID: ws})
	ops, _ := st.UserByName(context.Background(), ws, "ops")
	for range auth.MaxTokensPerUser {
		if _, _, err := svc.CreateToken(context.Background(), auth.NewToken{UserID: ops.ID, Name: "bulk", Read: true}); err != nil {
			t.Fatal(err)
		}
	}
	r := skirlCLI(t, dir, "", "token", "create", "ops", "--name", "101st", "--read")
	if r.code != 1 || r.stdout != "" || !strings.Contains(r.stderr, "too many tokens") {
		t.Fatalf("101st token: %+v", r)
	}
	skirlCLI(t, dir, "", "token", "revoke", "1").ok(t)
	skirlCLI(t, dir, "", "token", "create", "ops", "--name", "after a revoke", "--read").ok(t)
}
