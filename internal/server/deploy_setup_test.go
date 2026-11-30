// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/settings"
)

// testSetupToken is SKIRL_SETUP_TOKEN for tests that make the first admin.
const testSetupToken = "server-test-setup-token-0123456789"

// setupAdmin asks s to make the first admin, with token unless it is "".
func setupAdmin(s *Server, remote, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/setup/admin", strings.NewReader(`{"username":"stranger","password":"stranger-pass-123"}`))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = remote
	if token != "" {
		req.Header.Set("X-Setup-Token", token)
	}
	rec := httptest.NewRecorder()
	s.http.Handler.ServeHTTP(rec, req)
	return rec
}

// SEC1 DEPLOY1 (= AUTH4). Attacker 1 (a stranger who reaches a fresh server
// before its owner). Before 1.0.0-test.12, with the defaults (no
// SKIRL_SETUP_TOKEN, which nothing generated), anyone who reached the port
// created the first admin. Passing means a fresh server with default
// settings does not let a request from another machine, without the
// secret, create the admin; nor from this machine (a proxy on it is this
// machine too).
func TestSEC1_DEPLOY1_StrangerClaimsFreshServer(t *testing.T) {
	s, err := New(Config{DataDir: t.TempDir(), Mode: ModeSelfHosted}, testWeb, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	for _, remote := range []string{"203.0.113.5:40000", "192.168.1.50:40000", "127.0.0.1:40000", "[::1]:40000"} {
		for _, token := range []string{"", "replace-with-a-long-random-value", strings.Repeat("0", 64)} {
			if rec := setupAdmin(s, remote, token); rec.Code == http.StatusCreated {
				t.Errorf("a stranger at %s created the first admin on a default server with token %q: %d %s", remote, token, rec.Code, strings.TrimSpace(rec.Body.String()))
			}
		}
	}
}

// AUTH4, SEC3 B3: while no admin exists, every start makes a new setup
// token and prints it, on one line that says what it is for; only its
// hash is stored, so the token an earlier start printed is never shown
// again and stops working. With the newest the first admin is made; after
// that the step is closed for good, the token is forgotten, and nothing
// is printed at the next start.
func TestGeneratedSetupToken(t *testing.T) {
	dir := t.TempDir()
	var logged bytes.Buffer
	start := func() (*Server, string) {
		t.Helper()
		logged.Reset()
		s, err := New(Config{DataDir: dir, Mode: ModeSelfHosted}, testWeb, slog.New(slog.NewTextHandler(&logged, nil)))
		if err != nil {
			t.Fatal(err)
		}
		logSetup(s.log, s.setup, false)
		// Other start-up lines may come first (the data directory made
		// private, for one): at most one line carries the token, and it
		// says what the token is for.
		var tokenLines []string
		for _, line := range strings.Split(logged.String(), "\n") {
			if strings.Contains(line, "setup_token=") {
				tokenLines = append(tokenLines, line)
			}
		}
		tok := regexp.MustCompile(`setup_token=([0-9a-f]{64})`).FindStringSubmatch(logged.String())
		if tok == nil {
			if len(tokenLines) != 0 {
				t.Fatalf("a token line without a token: %q", logged.String())
			}
			return s, ""
		}
		if len(tokenLines) != 1 || !strings.Contains(tokenLines[0], "setup wizard asks for this setup token") {
			t.Fatalf("the log should say the token, and what it is for, on one line: %q", logged.String())
		}
		rows, _ := s.store.Settings(context.Background(), s.ws, "setup.")
		if strings.Contains(strings.Join(mapValues(rows), " "), tok[1]) || rows[settings.KeySetupTokenHash] == "" {
			t.Fatalf("stored %v: the hash, never the token", rows)
		}
		return s, tok[1]
	}

	s, first := start()
	if first == "" || s.setup.made != first || len(s.setup.hash) != 32 {
		t.Fatalf("a default server made no setup token: %q", logged.String())
	}
	_ = s.Close()

	// Started again before anyone signed up: a new token, printed; the
	// first one is not printed again and no longer works.
	s, second := start()
	t.Cleanup(func() { _ = s.Close() })
	if second == "" || second == first || strings.Contains(logged.String(), first) {
		t.Fatalf("second start's log %q: want a new token, never the first one", logged.String())
	}
	if rec := setupAdmin(s, "203.0.113.5:40000", "a-wrong-setup-token-of-good-length"); rec.Code != http.StatusForbidden {
		t.Fatalf("a wrong token: %d", rec.Code)
	}
	if rec := setupAdmin(s, "203.0.113.5:40000", first); rec.Code != http.StatusForbidden {
		t.Fatalf("the token an earlier start printed: %d %s, want 403", rec.Code, rec.Body)
	}
	if rec := setupAdmin(s, "203.0.113.5:40000", second); rec.Code != http.StatusCreated {
		t.Fatalf("the newest token: %d %s", rec.Code, rec.Body)
	}
	if rec := setupAdmin(s, "203.0.113.5:40000", second); rec.Code != http.StatusConflict {
		t.Fatalf("a second first admin: %d", rec.Code)
	}
	rows, _ := s.store.Settings(context.Background(), s.ws, "setup.")
	if rows[settings.KeySetupTokenHash] != "" || rows[settings.KeySetupClosed] == "" {
		t.Fatalf("after the first admin: %v, want the hash gone and the step closed", rows)
	}
	_ = s.Close()

	// With an admin, a start prints no token and makes none.
	s, third := start()
	if third != "" || s.setup.hash != nil || strings.Contains(logged.String(), "no admin account yet") {
		t.Fatalf("a start after the first admin: %q", logged.String())
	}
	_ = s.Close()
}

// SEC3 B3: SKIRL_SETUP_TOKEN, when set, wins: nothing is printed, a token
// an earlier start made stops working, and the environment's works.
func TestSetupTokenFromEnvironmentWins(t *testing.T) {
	dir := t.TempDir()
	var logged bytes.Buffer
	s, err := New(Config{DataDir: dir, Mode: ModeSelfHosted}, testWeb, slog.New(slog.NewTextHandler(&logged, nil)))
	if err != nil {
		t.Fatal(err)
	}
	made := s.setup.made
	_ = s.Close()
	logged.Reset()
	s, err = New(Config{DataDir: dir, Mode: ModeSelfHosted, SetupToken: testSetupToken}, testWeb, slog.New(slog.NewTextHandler(&logged, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	logSetup(s.log, s.setup, true)
	if made == "" || s.setup.made != "" || strings.Contains(logged.String(), "setup_token=") || !strings.Contains(logged.String(), "SKIRL_SETUP_TOKEN") {
		t.Fatalf("with SKIRL_SETUP_TOKEN set: %q", logged.String())
	}
	rows, _ := s.store.Settings(context.Background(), s.ws, "setup.")
	if rows[settings.KeySetupTokenHash] != "" {
		t.Fatalf("the earlier start's hash is kept: %v", rows)
	}
	if rec := setupAdmin(s, "203.0.113.5:40000", made); rec.Code != http.StatusForbidden {
		t.Fatalf("the token an earlier start made: %d, want 403", rec.Code)
	}
	if rec := setupAdmin(s, "203.0.113.5:40000", testSetupToken); rec.Code != http.StatusCreated {
		t.Fatalf("SKIRL_SETUP_TOKEN: %d %s", rec.Code, rec.Body)
	}
}

// AUTH4: closed for good. Even with every account gone, the wizard's first
// step stays shut: the first admin is then made on the machine.
func TestSetupClosedForGood(t *testing.T) {
	dir := t.TempDir()
	s, err := New(Config{DataDir: dir, Mode: ModeSelfHosted, SetupToken: testSetupToken}, testWeb, discardLogger())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	// A person made on the command line, not through the wizard.
	svc := auth.NewService(auth.Config{Store: s.store, WorkspaceID: s.ws, Params: &auth.Params{Memory: 64, Time: 1, Threads: 1, SaltLen: 16, KeyLen: 32}})
	u, err := svc.CreateUser(ctx, auth.NewUser{Username: "ann", Password: "ann-password-1"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.store.DeleteUser(ctx, s.ws, u.ID); err != nil {
		t.Fatal(err)
	}
	if rec := setupAdmin(s, "127.0.0.1:1", testSetupToken); rec.Code != http.StatusConflict {
		t.Fatalf("with every account deleted: %d %s, want 409", rec.Code, rec.Body)
	}
	_ = s.Close()
	s, err = New(Config{DataDir: dir, Mode: ModeSelfHosted, SetupToken: testSetupToken}, testWeb, discardLogger())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if rec := setupAdmin(s, "127.0.0.1:1", testSetupToken); rec.Code != http.StatusConflict || s.setup.hash != nil {
		t.Fatalf("after a restart: %d, token kept %v", rec.Code, s.setup.hash != nil)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/setup/state", nil)
	rec := httptest.NewRecorder()
	s.http.Handler.ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), `"needs_admin":false,"token_required":false`) {
		t.Fatalf("state %s", rec.Body)
	}
}

// AUTH4: SKIRL_SETUP_TOKEN must be a secret: the examples' placeholders and
// short values are refused at start, while setup is open. Once anyone has
// an account the variable does nothing, so a working install never stops
// for it.
func TestSetupTokenFromTheEnvironment(t *testing.T) {
	for _, bad := range []string{"replace-with-a-long-random-value", "<64 random hex characters>", "<output of: openssl rand -hex 32>", "let-me-in", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"} {
		_, err := New(Config{DataDir: t.TempDir(), Mode: ModeSelfHosted, SetupToken: bad}, testWeb, discardLogger())
		if !errors.Is(err, auth.ErrSetupTokenShort) && !errors.Is(err, auth.ErrSetupTokenPlaceholder) {
			t.Errorf("SKIRL_SETUP_TOKEN=%q: %v, want it refused", bad, err)
		}
	}
	dir := t.TempDir()
	s, err := New(Config{DataDir: dir, Mode: ModeSelfHosted, SetupToken: testSetupToken}, testWeb, discardLogger())
	if err != nil {
		t.Fatal(err)
	}
	if s.setup.made != "" {
		t.Fatal("a token was made although SKIRL_SETUP_TOKEN is set")
	}
	if rec := setupAdmin(s, "203.0.113.5:1", testSetupToken); rec.Code != http.StatusCreated {
		t.Fatalf("with SKIRL_SETUP_TOKEN: %d %s", rec.Code, rec.Body)
	}
	_ = s.Close()
	s, err = New(Config{DataDir: dir, Mode: ModeSelfHosted, SetupToken: "replace-with-a-long-random-value"}, testWeb, discardLogger())
	if err != nil {
		t.Fatalf("a placeholder left in place after setup stopped the server: %v", err)
	}
	_ = s.Close()
}

func mapValues(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}
	return out
}
