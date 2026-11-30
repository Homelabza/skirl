// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"log/slog"
	"strings"
)

// TemplateRename is a saved template the upgrade renamed (docs/specs/T4.md,
// item 4): auto and forgejo always mean the built-ins generic and gitea, so
// migration 0015 gave a template saved under one of them another name.
// Admin → Templates notes it until an admin dismisses it.
type TemplateRename struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// renamedPrefix keys the notes migration 0015 writes in settings:
// templates.renamed.<old name> = <new name>.
const renamedPrefix = "templates.renamed."

// renameMigration is the migration that renames them.
const renameMigration = 15

// TemplateRenames lists the renames not dismissed yet, by old name.
func (s *SQLite) TemplateRenames(ctx context.Context, workspaceID int64) ([]TemplateRename, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT key, value FROM settings
		WHERE workspace_id = $1 AND substr(key, 1, length($2)) = $2 ORDER BY key`, workspaceID, renamedPrefix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TemplateRename{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out = append(out, TemplateRename{From: strings.TrimPrefix(k, renamedPrefix), To: v})
	}
	return out, rows.Err()
}

// DismissTemplateRenames deletes the notes; the templates keep their new
// names.
func (s *SQLite) DismissTemplateRenames(ctx context.Context, workspaceID int64) error {
	_, err := s.writer.ExecContext(ctx, `DELETE FROM settings WHERE workspace_id = $1 AND substr(key, 1, length($2)) = $2`,
		workspaceID, renamedPrefix)
	return err
}

// logTemplateRenames says which templates were renamed, in the log of the
// start that ran migration 0015 (OpenSQLiteWith), so once.
func (s *SQLite) logTemplateRenames(ctx context.Context, log *slog.Logger) {
	rows, err := s.reader.QueryContext(ctx, `SELECT key, value FROM settings
		WHERE substr(key, 1, length($1)) = $1 ORDER BY workspace_id, key`, renamedPrefix)
	if err != nil {
		log.Warn("reading the templates renamed on upgrade failed", "err", err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if rows.Scan(&k, &v) == nil {
			log.Warn("a saved template was renamed: auto and forgejo always mean the built-ins generic and gitea now",
				"from", strings.TrimPrefix(k, renamedPrefix), "to", v)
		}
	}
}
