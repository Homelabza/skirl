// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
)

// The old default list of trusted proxies, which migration 0025 stores for
// an install that was set up before it (docs/specs/SEC2.md, AUTH2).
const oldTrustedList = "127.0.0.0/8,::1,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16,fc00::/7"

// 0024: after the first admin, a server leaves the setup token's hash
// empty.
func fillSetupClosed(t *testing.T, db *sql.DB, d *upgradeData) {
	execAll(t, db, fmt.Sprintf(`INSERT INTO settings (workspace_id, key, value) VALUES (%d, 'setup.token_hash', '')`, d.ws))
}

func checkSetupClosed(t *testing.T, s *SQLite, d *upgradeData) {
	ctx := context.Background()
	rows, err := s.Settings(ctx, d.ws, "setup.")
	if err != nil || rows["setup.closed_at"] == "" || rows["setup.token_hash"] != "" {
		t.Errorf("setup rows %v %v: the step closed, the hash empty", rows, err)
	}
	u := User{WorkspaceID: d.ws, Username: "late", PasswordHash: "x", CreatedAt: d.now}
	if err := s.CreateFirstAdmin(ctx, &u); !errors.Is(err, ErrConflict) {
		t.Errorf("a first admin on a set-up install: %v", err)
	}
}

// 0025: the admin later trusted only their proxy.
func fillProxyTrustedKept(t *testing.T, db *sql.DB, d *upgradeData) {
	execAll(t, db, fmt.Sprintf(`UPDATE settings SET value = '127.0.0.0/8,::1,172.18.0.2' WHERE workspace_id = %d AND key = 'proxy.trusted'`, d.ws))
}

// 0026 (SEC3, AUTH7): a token made in a session after the upgrade says so;
// the tokens made before say nothing of where they were made.
func fillTokenOrigins(t *testing.T, db *sql.DB, d *upgradeData) {
	execAll(t, db, fmt.Sprintf(`INSERT OR IGNORE INTO token_origins (token_id, made_by)
		SELECT id, 'session' FROM tokens WHERE token_hash = '%s'`, hashToken(currentToken)))
}

func checkTokenOrigins(t *testing.T, s *SQLite, _ *upgradeData) {
	ctx := context.Background()
	for hash, want := range map[string]string{hashToken(legacyToken): "", hashToken(currentToken): TokenMadeBySession} {
		tk, _, err := s.TokenByHash(ctx, hash)
		if err != nil || tk.MadeBy != want {
			t.Errorf("token %s: made_by %q %v, want %q", tk.Name, tk.MadeBy, err, want)
		}
	}
}

func checkProxyTrustedKept(t *testing.T, s *SQLite, d *upgradeData) {
	rows, err := s.Settings(context.Background(), d.ws, "proxy.trusted")
	if err != nil || rows["proxy.trusted"] != "127.0.0.0/8,::1,172.18.0.2" {
		t.Errorf("proxy.trusted %v %v: the admin's own list, kept", rows, err)
	}
}

// AUTH2, upgrade: an install set up before 0025 that never stored a list
// keeps the old default, now stored; one that stored its own keeps that.
func TestUpgradeKeepsTheTrustedListInUse(t *testing.T) {
	ctx := context.Background()
	for _, own := range []string{"", "10.0.0.5"} {
		path := filepath.Join(t.TempDir(), "skirl.db")
		d := buildAtSchema(t, path, 24)
		if own != "" {
			db := rawOpen(t, path)
			execAll(t, db, fmt.Sprintf(`INSERT INTO settings (workspace_id, key, value) VALUES (%d, 'proxy.trusted', '%s')`, d.ws, own))
			_ = db.Close()
		}
		s, err := OpenSQLite(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		want := own
		if want == "" {
			want = oldTrustedList
		}
		if rows, err := s.Settings(ctx, d.ws, "proxy.trusted"); err != nil || rows["proxy.trusted"] != want {
			t.Errorf("stored list %q: after the upgrade %v %v, want %q", own, rows, err, want)
		}
		_ = s.Close()
	}
}

// A new database, and one nobody has signed up to, store no list: the new
// default (this machine only) applies.
func TestFreshInstallStoresNoTrustedList(t *testing.T) {
	s, _ := openTest(t)
	ws, err := s.DefaultWorkspace(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if rows, err := s.Settings(context.Background(), ws.ID, "proxy."); err != nil || len(rows) != 0 {
		t.Fatalf("a fresh database's proxy rows: %v %v", rows, err)
	}
}

// AUTH4: the first account, however it is made, closes the setup step for
// good; deleting every account does not open it again.
func TestFirstAccountClosesSetup(t *testing.T) {
	ctx := context.Background()
	for _, how := range []string{"user add", "first admin"} {
		s, _ := openTest(t)
		ws, err := s.DefaultWorkspace(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if rows, _ := s.Settings(ctx, ws.ID, "setup.closed_at"); len(rows) != 0 {
			t.Fatalf("a fresh database is closed already: %v", rows)
		}
		u := User{WorkspaceID: ws.ID, Username: "ann", PasswordHash: "x", Role: RoleAdmin, CreatedAt: 1}
		if how == "user add" {
			err = s.CreateUser(ctx, &u)
		} else {
			err = s.CreateFirstAdmin(ctx, &u)
		}
		if err != nil {
			t.Fatal(err)
		}
		if rows, _ := s.Settings(ctx, ws.ID, "setup.closed_at"); rows["setup.closed_at"] == "" {
			t.Fatalf("%s: the step is not closed", how)
		}
		if _, err := s.writer.ExecContext(ctx, `DELETE FROM users`); err != nil {
			t.Fatal(err)
		}
		late := User{WorkspaceID: ws.ID, Username: "eve", PasswordHash: "x", CreatedAt: 2}
		if err := s.CreateFirstAdmin(ctx, &late); !errors.Is(err, ErrConflict) {
			t.Fatalf("%s, then every account deleted: a new first admin %v, want ErrConflict", how, err)
		}
	}
}
