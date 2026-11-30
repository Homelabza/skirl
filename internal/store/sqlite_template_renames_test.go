// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
)

// templateText is every column of a template, to compare in one go.
func templateText(tp Template) string {
	s := func(p *string) string {
		if p == nil {
			return "<nil>"
		}
		return *p
	}
	return strings.Join([]string{s(tp.Title), s(tp.Message), s(tp.Priority), s(tp.Tags), s(tp.Click), s(tp.SequenceID), s(tp.Event),
		tp.Actions, tp.Events, tp.Reply, fmt.Sprint(tp.UpdatedAt), tp.UpdatedBy}, "|")
}

// checkAliasTemplatesRenamed: the templates fill 11 saved as auto and
// forgejo have new names after migration 0015, with every part kept; the
// one already called auto-saved is untouched (docs/specs/T4.md, item 4).
func checkAliasTemplatesRenamed(t *testing.T, s *SQLite, d *upgradeData) {
	t.Helper()
	ctx := context.Background()
	for name, want := range map[string]string{
		"auto-saved-2":  fmt.Sprintf(`A {{.t}}|A {{.m}}|4|a|https://example.com/a|a-{{.id}}|{{.e}}|[{"label":"Open","url":"https://example.com/a"}]|[{"id":"up","label":"Up","default":true}]|ok|%d|bob`, d.now-60),
		"forgejo-saved": fmt.Sprintf(`F {{.t}}|<nil>|<nil>|<nil>|<nil>|<nil>|<nil>|[]|[]|empty|%d|`, d.now-120),
		"auto-saved":    fmt.Sprintf(`S|S|<nil>|<nil>|<nil>|<nil>|<nil>|[]|[]||%d|ann`, d.now),
	} {
		tp, err := s.TemplateByName(ctx, d.ws, name)
		if got := templateText(tp); err != nil || got != want {
			t.Errorf("%s:\n got %s (%v)\nwant %s", name, got, err, want)
		}
	}
	for _, gone := range []string{"auto", "forgejo"} {
		if _, err := s.TemplateByName(ctx, d.ws, gone); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s is still a template's name: %v", gone, err)
		}
	}
}

// A 1.0.0-test.8 database (schema 13) with templates saved as auto and
// forgejo: the upgrade renames them, notes each rename until an admin
// dismisses it, and says so in the log of that start only.
func TestAliasTemplatesRenamedOnUpgrade(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "skirl.db")
	d := buildAtSchema(t, path, 13)
	var log bytes.Buffer
	open := func() *SQLite {
		log.Reset()
		s, err := OpenSQLiteWith(ctx, path, OpenOptions{BackupDir: filepath.Join(dir, "backups"), Version: "v1.0.0",
			Log: slog.New(slog.NewTextHandler(&log, nil))})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open()
	checkAliasTemplatesRenamed(t, s, d)
	renames, err := s.TemplateRenames(ctx, d.ws)
	if err != nil || fmt.Sprint(renames) != "[{auto auto-saved-2} {forgejo forgejo-saved}]" {
		t.Errorf("renames %v %v", renames, err)
	}
	for _, line := range []string{"from=auto to=auto-saved-2", "from=forgejo to=forgejo-saved"} {
		if !strings.Contains(log.String(), "a saved template was renamed: auto and forgejo always mean the built-ins generic and gitea now") ||
			!strings.Contains(log.String(), line) {
			t.Errorf("log lacks %q:\n%s", line, log.String())
		}
	}
	_ = s.Close()

	// The next start says nothing; the note stays until dismissed.
	s = open()
	if strings.Contains(log.String(), "renamed") {
		t.Errorf("logged again:\n%s", log.String())
	}
	if r, _ := s.TemplateRenames(ctx, d.ws); len(r) != 2 {
		t.Errorf("renames on the next start: %v", r)
	}
	if err := s.DismissTemplateRenames(ctx, d.ws); err != nil {
		t.Fatal(err)
	}
	if r, _ := s.TemplateRenames(ctx, d.ws); len(r) != 0 {
		t.Errorf("after dismissing: %v", r)
	}
	// Dismissing keeps the templates and every other setting.
	checkAliasTemplatesRenamed(t, s, d)
	if set, _ := s.Settings(ctx, d.ws, "setup."); set["setup.base_url"] != "https://notify.example.com" {
		t.Errorf("settings: %v", set)
	}
	_ = s.Close()
}

// A new database, or one without such templates, has nothing to say.
func TestNoTemplateRenamedWithoutAliasTemplates(t *testing.T) {
	ctx := context.Background()
	var log bytes.Buffer
	s, err := OpenSQLiteWith(ctx, filepath.Join(t.TempDir(), "skirl.db"), OpenOptions{Log: slog.New(slog.NewTextHandler(&log, nil))})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	ws, _ := s.DefaultWorkspace(ctx)
	if r, err := s.TemplateRenames(ctx, ws.ID); err != nil || len(r) != 0 || strings.Contains(log.String(), "renamed") {
		t.Errorf("renames %v %v; log %s", r, err, log.String())
	}
}
