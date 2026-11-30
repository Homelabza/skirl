// SPDX-License-Identifier: AGPL-3.0-only

package backup

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/homelabza/skirl/internal/server"
)

// publishFile sends a file as ann and returns its URL's path.
func publishFile(t *testing.T, srv *running, pass, topic, body string) string {
	t.Helper()
	code, out := srv.do(t, http.MethodPut, "/"+topic, "ann", pass, body, map[string]string{"Filename": "secret.txt"})
	var m struct {
		Attachment struct{ URL string } `json:"attachment"`
	}
	if code != 200 || json.Unmarshal([]byte(out), &m) != nil || !strings.Contains(m.Attachment.URL, "/file/") {
		t.Fatalf("publish a file: %d %s", code, out)
	}
	return m.Attachment.URL[strings.Index(m.Attachment.URL, "/file/"):]
}

// dbValues is every text value of the database's attachments table and of
// its messages' attachment column, with the JSON's own values: what a
// database-only backup tells its holder about the files.
func dbValues(t *testing.T, path string) []string {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	var out []string
	for _, q := range []string{
		`SELECT id FROM attachments`, `SELECT message_id FROM attachments`, `SELECT name FROM attachments`,
		`SELECT j.value FROM messages m, json_each(m.attachment) j WHERE m.attachment <> '' AND j.type = 'text'`,
	} {
		rows, err := db.Query(q)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var v string
			if err := rows.Scan(&v); err != nil {
				t.Fatal(err)
			}
			out = append(out, v)
		}
		_ = rows.Close()
	}
	return out
}

// SEC2 DATA4. Attacker 8: whoever holds a backup made without
// --with-attachments, or a copy of skirl.db. attachments.id was in clear
// and was the whole credential for GET /file/<id>, which takes no sign-in,
// so one database file gave every file still on the server. Passing means
// nothing in a database-only backup makes a URL that downloads a file:
// not the values it holds (tried as they are, with the file's ending, and
// cut to a file link's length), and the link is nowhere in its bytes; the
// file still downloads by its link, and a replay gives the same URL the
// publish did.
func TestDATA4_DatabaseOnlyBackupCannotDownloadFiles(t *testing.T) {
	dir := t.TempDir()
	srv := start(t, dir)
	pass := secret(t)
	if code, body := srv.do(t, http.MethodPost, "/api/v1/setup/admin", "", "", fmt.Sprintf(`{"username":"ann","password":%q}`, pass), map[string]string{"Content-Type": "application/json", "X-Setup-Token": setupToken}); code != 201 {
		t.Fatalf("admin: %d %s", code, body)
	}
	path := publishFile(t, srv, pass, "private-files", "the contents of a private file")
	link := strings.TrimSuffix(strings.TrimPrefix(path, "/file/"), ".txt")
	// A private topic's file goes, by its link, to whoever may read the
	// topic (SEC3 AUTHZ7): ann.
	if code, body := srv.do(t, http.MethodGet, path, "ann", pass, "", nil); code != 200 || body != "the contents of a private file" {
		t.Fatalf("the file by its link: %d %s", code, body)
	}
	dest := filepath.Join(t.TempDir(), "db-only.db")
	if _, err := Create(context.Background(), dir, dest, "test", false); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte(link)) {
		t.Errorf("the database-only backup holds the file's link %q", link)
	}
	values := dbValues(t, dest)
	if len(values) < 4 {
		t.Fatalf("the backup tells nothing of the file? %v", values)
	}
	for _, v := range values {
		tries := []string{"/file/" + v, "/file/" + v + ".txt"}
		if len(v) > 32 {
			tries = append(tries, "/file/"+v[:32], "/file/"+v[:32]+".txt", "/file/"+v[len(v)-32:])
		}
		for _, p := range tries {
			// With a reader's password: only the file's link itself would get it.
			if code, _ := srv.do(t, http.MethodGet, p, "ann", pass, "", nil); code != 404 {
				t.Errorf("GET %s from the backup's %q: %d, want 404", p, v, code)
			}
		}
	}
	// Clients go on as before: a replay names the file by the same URL.
	code, body := srv.do(t, http.MethodGet, "/private-files/json?poll=1", "ann", pass, "", nil)
	if code != 200 || !strings.Contains(body, path) {
		t.Errorf("the replay's URL: %d %s; want %s", code, body, path)
	}
}

// SEC2 DATA3: skirl restore into a data directory that exists already
// (made by hand, open to everyone) leaves it readable by its owner only.
func TestRestoreMakesTheDataDirPrivate(t *testing.T) {
	src := t.TempDir()
	srv := start(t, src)
	srv.stop()
	dest := filepath.Join(t.TempDir(), "db.db")
	if _, err := Create(context.Background(), src, dest, "test", false); err != nil {
		t.Fatal(err)
	}
	into := filepath.Join(t.TempDir(), "data")
	if err := os.Mkdir(into, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(into, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Restore(context.Background(), dest, into, false); err != nil {
		t.Fatal(err)
	}
	if p := server.PrivacyProblem(into); p != "" {
		t.Errorf("after the restore: %s", p)
	}
}

// An upgrade keeps every link already sent: a file stored by a release
// before 1.0.0-test.12 (its id in clear) still downloads by the same URL,
// replays name it the same way, and after the upgrade a database-only
// backup no longer holds the id.
func TestDATA4_UpgradeKeepsLinksAlreadySent(t *testing.T) {
	dir := t.TempDir()
	srv := start(t, dir)
	pass := secret(t)
	if code, body := srv.do(t, http.MethodPost, "/api/v1/setup/admin", "", "", fmt.Sprintf(`{"username":"ann","password":%q}`, pass), map[string]string{"Content-Type": "application/json", "X-Setup-Token": setupToken}); code != 201 {
		t.Fatalf("admin: %d %s", code, body)
	}
	path := publishFile(t, srv, pass, "old-files", "sent before the upgrade")
	link := strings.TrimSuffix(strings.TrimPrefix(path, "/file/"), ".txt")
	srv.stop()

	// As 1.0.0-test.11 stored it: the link in both places, migration 0023 to come.
	db, err := sql.Open("sqlite", filepath.Join(dir, server.DatabaseFile))
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		fmt.Sprintf(`UPDATE attachments SET id = '%s'`, link),
		fmt.Sprintf(`UPDATE messages SET attachment = json_set(attachment, '$.file', '%s') WHERE attachment <> ''`, link),
		`DELETE FROM schema_migrations WHERE version = 23`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	_ = db.Close()

	srv = start(t, dir) // migrates
	if code, body := srv.do(t, http.MethodGet, path, "ann", pass, "", nil); code != 200 || body != "sent before the upgrade" {
		t.Errorf("the link sent before the upgrade: %d %s", code, body)
	}
	if code, body := srv.do(t, http.MethodGet, "/old-files/json?poll=1", "ann", pass, "", nil); code != 200 || !strings.Contains(body, path) {
		t.Errorf("the replay after the upgrade: %d %s; want %s", code, body, path)
	}
	dest := filepath.Join(t.TempDir(), "after.db")
	if _, err := Create(context.Background(), dir, dest, "test", false); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(dest); bytes.Contains(raw, []byte(link)) {
		t.Errorf("a backup made after the upgrade holds the link %q", link)
	}
}
