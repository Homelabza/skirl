// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/store"
	"github.com/homelabza/skirl/internal/textsafe"
	"github.com/homelabza/skirl/internal/tmpl"
)

// hostileName is what a member could put in a name before SEC3 (and what
// a database or a backup may still hold): a window title, cursor up, erase
// line, an OSC 52 clipboard write, a C1 CSI, CR, a bidi override and a line
// break with a fake row after it.
const hostileName = "ci\x1b]0;title\x07\x1b[1A\x1b[2K\x1b]52;c;ZWNobyBoaQ==\x07\u009b2J\r\u202egnp.exe\nfake  row"

// terminalAct is the first character of out a terminal would act on (a
// control character other than the newline and the tab, a bidi control,
// a line separator, or a byte that is not UTF-8), or -1.
func terminalAct(out string) int {
	for i := 0; i < len(out); {
		r, size := utf8.DecodeRuneInString(out[i:])
		if (r == utf8.RuneError && size == 1) || (r != '\n' && r != '\t' && textsafe.Control(r)) {
			return i
		}
		i += size
	}
	return -1
}

// XSS5: names that people choose for themselves reached an admin's terminal
// unfiltered. auth.checkName (token names, topic and user display names)
// only checked length and UTF-8, so a member (attacker 3) could name a token
// with ESC/BEL control sequences through POST /api/v1/tokens; `skirl token
// list` then wrote them raw to the admin's terminal: OSC 52 writes the
// admin's clipboard in terminals that allow it, cursor-up/erase-line hide
// or fake rows (a row that looks revoked, a token that is not there).
// Passing means: no C0/C1 control character from stored data reaches the
// CLI's output (escaped or replaced), or such names are refused at the API.
//
// SEC3 made it cover both halves and every command: the API refuses such a
// name now, and a database that holds them anyway (from before, or from a
// backup) is driven through every command that prints, which must show
// each value escaped on its own line.
func TestSEC1_XSS5_CLITokenListPrintsTerminalEscapes(t *testing.T) {
	dir := t.TempDir()
	skirlCLI(t, dir, "ops-password\n", "user", "add", "--admin", "ops", "--password-stdin").ok(t)
	skirlCLI(t, dir, "ann-password\n", "user", "add", "ann", "--password-stdin").ok(t)
	st, ws := openData(t, dir)
	ctx := context.Background()
	ann, err := st.UserByName(ctx, ws, "ann")
	if err != nil {
		t.Fatal(err)
	}
	// What a member can send as "name" to POST /api/v1/tokens, and as the
	// name shown for themselves: refused at the API now.
	svc := auth.NewService(auth.Config{Store: st, WorkspaceID: ws})
	if _, _, err := svc.CreateToken(ctx, auth.NewToken{UserID: ann.ID, Name: hostileName, Read: true}); !errors.Is(err, auth.ErrNameInvalid) {
		t.Errorf("a token named with terminal escapes: %v, want refused", err)
	}
	if _, err := svc.UpdateUser(ctx, ann.ID, store.UserChange{DisplayName: ptr(hostileName)}); !errors.Is(err, auth.ErrNameInvalid) {
		t.Errorf("a display name with terminal escapes: %v, want refused", err)
	}

	// A database that holds them anyway, written past the API.
	seedHostile(t, st, ws, ann)
	_ = st.Close()

	hostileFile := filepath.Join(t.TempDir(), "x.txt")
	if err := os.WriteFile(hostileFile, []byte("{{ .title }}"), 0o600); err != nil {
		t.Fatal(err)
	}
	backupPath := filepath.Join(t.TempDir(), "b\x1b]0;x\x07.db")
	for _, c := range []struct {
		args  []string
		stdin string
		rows  int // lines of a table, header included; 0: not a table
	}{
		{[]string{"user", "list"}, "", 4},
		{[]string{"token", "list"}, "", 3},
		{[]string{"token", "list", "ann"}, "", 2},
		{[]string{"topic", "list"}, "", 3},
		{[]string{"template", "list"}, "", 0},
		{[]string{"template", "show", "evil"}, "", 0},
		{[]string{"topic", "set", "evil\x1b[2K", "--retention-days", "3"}, "", 0},
		{[]string{"topic", "grant", "evil\x1b[2K", "ann", "--read"}, "", 0},
		{[]string{"topic", "revoke", "evil\x1b[2K", "ann"}, "", 0},
		{[]string{"topic", "revoke", "evil\x1b[2K", "ann"}, "", 0}, // the error: no access entry on …
		{[]string{"token", "create", "ann", "--name", "fine", "--read"}, "", 0},
		{[]string{"token", "revoke", "1"}, "", 0},
		{[]string{"user", "passwd", "ann", "--password-stdin"}, "new-password-1\n", 0},
		{[]string{"user", "disable", "ann"}, "", 0},
		{[]string{"user", "enable", "ann"}, "", 0},
		{[]string{"user", "passwd", "no\x1b]52;c;eA==\x07one", "--password-stdin"}, "x\n", 0},
		{[]string{"template", "show", "no\x1b[2Kne"}, "", 0},
		{[]string{"template", "set", "fine", "--title", hostileFile}, "", 0},
		{[]string{"template", "delete", "fine"}, "", 0},
		{[]string{"user", "nosuch\x1b[2K"}, "", 0},
		{[]string{"backup", backupPath}, "", 0},
		{[]string{"restore", "--data-dir", filepath.Join(t.TempDir(), "r"), backupPath}, "", 0},
		{[]string{"restore", "--data-dir", filepath.Join(t.TempDir(), "r"), "/nonexistent/\x1b]0;x\x07"}, "", 0},
		{[]string{"health", "--listen", "\x1b[2K"}, "", 0},
		{[]string{"serve", "--listen", "x\x1b]52;c;eA==\x07"}, "", 0},
		{[]string{"user", "delete", "ann"}, "", 0},
	} {
		r := skirlCLI(t, dir, c.stdin, c.args...)
		for _, out := range []string{r.stdout, r.stderr} {
			if i := terminalAct(out); i >= 0 {
				t.Errorf("skirl %q wrote %q to the terminal: %q", c.args, out[i:min(i+8, len(out))], out)
			}
		}
		if c.rows > 0 {
			if n := strings.Count(r.stdout, "\n"); n != c.rows {
				t.Errorf("skirl %q: %d lines, want %d (a value broke its row):\n%s", c.args, n, c.rows, r.stdout)
			}
			if strings.Contains(r.stdout, "\nfake") {
				t.Errorf("skirl %q: a value's line break made a row of its own:\n%s", c.args, r.stdout)
			}
		}
		if c.args[1] == "list" && !strings.Contains(r.stdout, `\x1b]52;c;ZWNobyBoaQ==\a`) {
			t.Errorf("skirl %q does not show the hostile value escaped:\n%s", c.args, r.stdout)
		}
	}
	// What template show prints, escaped, still reads back as the template.
	r := skirlCLI(t, dir, "", "template", "show", "evil").ok(t)
	f, err := tmpl.ParseFile(r.stdout)
	if err != nil || f.Title == nil || *f.Title != hostileName || f.Message == nil || *f.Message != "line\n"+hostileName+"\n" ||
		len(f.Actions) != 1 || f.Actions[0].Label != strings.NewReplacer("\r", " ", "\n", " ").Replace(hostileName) {
		t.Errorf("template show does not read back the same: %v\n%s", err, r.stdout)
	}
}

// seedHostile writes hostile names where the API would refuse them: a
// person's name shown, a user name, a token's name, a topic's name, a
// template's name and text, and who changed it.
func seedHostile(t *testing.T, st store.Store, ws int64, ann store.User) {
	t.Helper()
	ctx := context.Background()
	if _, err := st.UpdateUser(ctx, ws, ann.ID, store.UserChange{DisplayName: ptr(hostileName)}); err != nil {
		t.Fatal(err)
	}
	evil := &store.User{WorkspaceID: ws, Username: "mal\x1b]52;c;ZWNobyBoaQ==\x07lory\nfake", DisplayName: hostileName,
		PasswordHash: ann.PasswordHash, Role: "member", CreatedAt: 1}
	if err := st.CreateUser(ctx, evil); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateToken(ctx, &store.Token{WorkspaceID: ws, UserID: ann.ID, Name: hostileName, Hash: "h1", DisplayPrefix: "ab\x1b[2Kcd",
		CanRead: true, CreatedAt: 1}, 100); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateToken(ctx, &store.Token{WorkspaceID: ws, UserID: evil.ID, Name: "ok", Hash: "h2", DisplayPrefix: "wxyz",
		CanRead: true, CreatedAt: 1}, 100); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		by   int64
	}{{"evil\x1b[2K", evil.ID}, {"plain", ann.ID}} {
		if _, _, err := st.CreateTopic(ctx, store.Topic{WorkspaceID: ws, Name: c.name, Visibility: "private", RetentionDays: 30, CreatedAt: 1}, c.by); err != nil {
			t.Fatal(err)
		}
	}
	msg := "line\n" + hostileName + "\n"
	if _, err := st.PutTemplate(ctx, ws, store.Template{Name: "evil", Title: ptr(hostileName), Message: &msg, Actions: `[{"label":"` + jsonEscape(hostileName) + `","url":"https://e.example"}]`, Events: "[]"}, evil.ID, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := st.PutTemplate(ctx, ws, store.Template{Name: "evil\x1b]0;t\x07name", Title: ptr("x"), Actions: "[]", Events: "[]"}, evil.ID, 1); err != nil {
		t.Fatal(err)
	}
}

func ptr[T any](v T) *T { return &v }

func jsonEscape(s string) string {
	b, _ := json.Marshal(s)
	return string(b[1 : len(b)-1])
}

// What serve prints is its log, made by newLogger on the writer run gives
// it: a request's values in an attribute, an error or the message itself
// come out escaped, and a JSON log stays JSON with the same values.
func TestSEC1_XSS5_ServeLogIsEscaped(t *testing.T) {
	for _, format := range []string{"text", "json"} {
		var buf bytes.Buffer
		w := textsafe.NewWriter(&buf)
		log := newLogger(format, w)
		log.Info("request "+hostileName, "path", "/x\u009b2J"+hostileName, "err", errors.New(hostileName), slog.Group("g", "ua", "\u202e"+hostileName))
		_ = w.Flush()
		out := buf.String()
		if i := terminalAct(out); i >= 0 {
			t.Errorf("%s log wrote %q: %q", format, out[i:min(i+8, len(out))], out)
		}
		if strings.Count(out, "\n") != 1 {
			t.Errorf("%s log broke the line: %q", format, out)
		}
		if format == "json" {
			var m map[string]any
			if err := json.Unmarshal(buf.Bytes(), &m); err != nil || m["path"] != "/x\u009b2J"+hostileName || m["err"] != hostileName {
				t.Errorf("JSON log through the writer: %v %v", err, m)
			}
		}
	}
}
