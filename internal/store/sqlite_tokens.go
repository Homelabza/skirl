// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"database/sql"
	"errors"
)

// The column lists of the tokens table; no secret in them (only hashes are
// stored).
//
//nolint:gosec // G101: SQL, not a credential
const tokenSelect = `SELECT k.id, k.workspace_id, k.user_id, u.username, k.name, k.token_hash, k.display_prefix,
	COALESCE(k.scope_topic_id, 0), COALESCE(st.name, ''), k.can_read, k.can_publish,
	COALESCE(k.expires_at, 0), COALESCE(k.last_used_at, 0), k.created_at, COALESCE(k.revoked_at, 0),
	COALESCE(o.made_by, '')`

//nolint:gosec // G101: SQL, not a credential
const tokenFrom = ` FROM tokens k JOIN users u ON u.id = k.user_id LEFT JOIN topics st ON st.id = k.scope_topic_id
	LEFT JOIN token_origins o ON o.token_id = k.id`

func tokenDest(t *Token) []any {
	return []any{&t.ID, &t.WorkspaceID, &t.UserID, &t.Username, &t.Name, &t.Hash, &t.DisplayPrefix,
		&t.ScopeTopicID, &t.ScopeTopic, &t.CanRead, &t.CanPublish,
		&t.ExpiresAt, &t.LastUsedAt, &t.CreatedAt, &t.RevokedAt, &t.MadeBy}
}

// CreateToken stores t, and where it was made (t.MadeBy, if set), and sets
// t.ID, unless the owner already holds maxActive tokens that are neither
// revoked nor expired at t.CreatedAt (ErrLimit). The count and the insert
// are one statement on the single writer connection, so concurrent
// creations cannot overshoot.
func (s *SQLite) CreateToken(ctx context.Context, t *Token, maxActive int) error {
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	err = tx.QueryRowContext(ctx, `
		INSERT INTO tokens (workspace_id, user_id, name, token_hash, display_prefix, scope_topic_id,
		                    can_read, can_publish, expires_at, created_at)
		SELECT $1, $2, $3, $4, $5, $6, $7, $8, $9, $10
		WHERE $11 <= 0 OR (SELECT count(*) FROM tokens WHERE user_id = $2 AND revoked_at IS NULL
		                   AND (expires_at IS NULL OR expires_at > $10)) < $11
		RETURNING id`,
		t.WorkspaceID, t.UserID, t.Name, t.Hash, t.DisplayPrefix, nullInt(t.ScopeTopicID),
		t.CanRead, t.CanPublish, nullInt(t.ExpiresAt), t.CreatedAt, maxActive,
	).Scan(&t.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrLimit
	}
	if err != nil {
		return err
	}
	if err := recordOrigin(ctx, tx, t); err != nil {
		return err
	}
	return tx.Commit()
}

// recordOrigin stores where t was made (SEC3, AUTH7), when it is known.
func recordOrigin(ctx context.Context, tx *sql.Tx, t *Token) error {
	if t.MadeBy == "" {
		return nil
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO token_origins (token_id, made_by) VALUES ($1, $2)`, t.ID, t.MadeBy)
	return err
}

// TokenByHash returns the token and its owner.
func (s *SQLite) TokenByHash(ctx context.Context, hash string) (Token, User, error) {
	var t Token
	var u User
	err := s.reader.QueryRowContext(ctx, tokenSelect+`, `+userCols+tokenFrom+` WHERE k.token_hash = $1`, hash).
		Scan(append(tokenDest(&t), userDest(&u)...)...)
	if errors.Is(err, sql.ErrNoRows) {
		return Token{}, User{}, ErrNotFound
	}
	return t, u, err
}

// TokenByID returns a token of the workspace.
func (s *SQLite) TokenByID(ctx context.Context, workspaceID, id int64) (Token, error) {
	var t Token
	err := s.reader.QueryRowContext(ctx, tokenSelect+tokenFrom+` WHERE k.workspace_id = $1 AND k.id = $2`,
		workspaceID, id).Scan(tokenDest(&t)...)
	if errors.Is(err, sql.ErrNoRows) {
		return Token{}, ErrNotFound
	}
	return t, err
}

// ListTokens lists tokens by owner and creation order.
func (s *SQLite) ListTokens(ctx context.Context, workspaceID, userID int64) ([]Token, error) {
	query := tokenSelect + tokenFrom + ` WHERE k.workspace_id = $1 AND ($2 = 0 OR k.user_id = $2) ORDER BY u.username, k.id`
	rows, err := s.reader.QueryContext(ctx, query, workspaceID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Token
	for rows.Next() {
		var t Token
		if err := rows.Scan(tokenDest(&t)...); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// RevokeToken marks a token revoked. Revoking it again is not an error.
func (s *SQLite) RevokeToken(ctx context.Context, workspaceID, id, now int64) error {
	res, err := s.writer.ExecContext(ctx,
		`UPDATE tokens SET revoked_at = COALESCE(revoked_at, $1) WHERE workspace_id = $2 AND id = $3`,
		now, workspaceID, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		if err == nil {
			err = ErrNotFound
		}
		return err
	}
	return nil
}

// TouchToken records when a token was last used.
func (s *SQLite) TouchToken(ctx context.Context, id, now int64) error {
	_, err := s.writer.ExecContext(ctx, `UPDATE tokens SET last_used_at = $1 WHERE id = $2`, now, id)
	return err
}

// EnsureSettings stores each default that is not set yet.
func (s *SQLite) EnsureSettings(ctx context.Context, workspaceID int64, defaults map[string]string) error {
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for k, v := range defaults {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO settings (workspace_id, key, value) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`,
			workspaceID, k, v); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Settings returns the settings whose key starts with prefix.
func (s *SQLite) Settings(ctx context.Context, workspaceID int64, prefix string) (map[string]string, error) {
	rows, err := s.reader.QueryContext(ctx,
		`SELECT key, value FROM settings WHERE workspace_id = $1 AND substr(key, 1, length($2)) = $2`,
		workspaceID, prefix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]string)
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

// SetSetting stores one setting.
func (s *SQLite) SetSetting(ctx context.Context, workspaceID int64, key, value string) error {
	_, err := s.writer.ExecContext(ctx, `
		INSERT INTO settings (workspace_id, key, value) VALUES ($1, $2, $3)
		ON CONFLICT (workspace_id, key) DO UPDATE SET value = excluded.value`, workspaceID, key, value)
	return err
}

// UpdateToken renames a token or changes its expiry.
func (s *SQLite) UpdateToken(ctx context.Context, workspaceID, id int64, c TokenChange) (Token, error) {
	res, err := s.writer.ExecContext(ctx, `UPDATE tokens SET
		name = CASE WHEN $1 THEN $2 ELSE name END,
		expires_at = CASE WHEN $3 THEN $4 ELSE expires_at END
		WHERE workspace_id = $5 AND id = $6`,
		c.Name != nil, deref(c.Name), c.ExpiresAt != nil, nullInt(derefInt(c.ExpiresAt)), workspaceID, id)
	if err != nil {
		return Token{}, err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		if err == nil {
			err = ErrNotFound
		}
		return Token{}, err
	}
	return s.tokenByIDOn(ctx, s.writer, workspaceID, id)
}

// RotateToken inserts the replacement and revokes the old token in one
// transaction, so there is never a moment with both or neither.
func (s *SQLite) RotateToken(ctx context.Context, workspaceID, oldID int64, t *Token) error {
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `UPDATE tokens SET revoked_at = $1
		WHERE workspace_id = $2 AND id = $3 AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at > $1)`,
		t.CreatedAt, workspaceID, oldID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		if err == nil {
			err = ErrNotFound
		}
		return err
	}
	err = tx.QueryRowContext(ctx, `
		INSERT INTO tokens (workspace_id, user_id, name, token_hash, display_prefix, scope_topic_id,
		                    can_read, can_publish, expires_at, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) RETURNING id`,
		t.WorkspaceID, t.UserID, t.Name, t.Hash, t.DisplayPrefix, nullInt(t.ScopeTopicID),
		t.CanRead, t.CanPublish, nullInt(t.ExpiresAt), t.CreatedAt).Scan(&t.ID)
	if err != nil {
		return err
	}
	if err := recordOrigin(ctx, tx, t); err != nil {
		return err
	}
	// The replacement is the same sender: it keeps the old token's sequences.
	if err := moveSequences(ctx, tx, oldID, t.ID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *SQLite) tokenByIDOn(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, workspaceID, id int64) (Token, error) {
	var t Token
	err := q.QueryRowContext(ctx, tokenSelect+tokenFrom+` WHERE k.workspace_id = $1 AND k.id = $2`,
		workspaceID, id).Scan(tokenDest(&t)...)
	if errors.Is(err, sql.ErrNoRows) {
		return Token{}, ErrNotFound
	}
	return t, err
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func derefInt(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}
