// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

const userCols = `u.id, u.workspace_id, u.username, u.display_name, u.password_hash, u.role,
	u.can_create_topics, u.created_at, COALESCE(u.disabled_at, 0), u.last_login_at,
	COALESCE((SELECT sip.lock_after FROM sign_in_prefs sip WHERE sip.user_id = u.id), 0)`

func userDest(u *User) []any {
	return []any{&u.ID, &u.WorkspaceID, &u.Username, &u.DisplayName, &u.PasswordHash, &u.Role,
		&u.CanCreateTopics, &u.CreatedAt, &u.DisabledAt, &u.LastLoginAt, &u.LockAfter}
}

func scanUser(row interface{ Scan(...any) error }) (User, error) {
	var u User
	err := row.Scan(userDest(&u)...)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	return u, err
}

// CountUsers counts the workspace's users.
func (s *SQLite) CountUsers(ctx context.Context, workspaceID int64) (int, error) {
	var n int
	err := s.reader.QueryRowContext(ctx, `SELECT count(*) FROM users WHERE workspace_id = $1`, workspaceID).Scan(&n)
	return n, err
}

const insertUser = `INSERT INTO users (workspace_id, username, display_name, password_hash, role, can_create_topics, created_at)`

// CreateUser stores u; ErrConflict if the username is taken.
func (s *SQLite) CreateUser(ctx context.Context, u *User) error {
	err := s.writer.QueryRowContext(ctx, insertUser+`
		VALUES ($1, $2, $3, $4, $5, $6, $7) ON CONFLICT DO NOTHING RETURNING id`,
		u.WorkspaceID, u.Username, u.DisplayName, u.PasswordHash, u.Role, u.CanCreateTopics, u.CreatedAt,
	).Scan(&u.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrConflict
	}
	return err
}

// CreateFirstAdmin inserts u only if the workspace has no users and never
// had one (setup.closed_at, which the first account sets: migration 0024).
// One statement on the single writer connection, so two callers cannot
// both win.
func (s *SQLite) CreateFirstAdmin(ctx context.Context, u *User) error {
	err := s.writer.QueryRowContext(ctx, insertUser+`
		SELECT $1, $2, $3, $4, $5, $6, $7
		WHERE NOT EXISTS (SELECT 1 FROM users WHERE workspace_id = $1)
		  AND NOT EXISTS (SELECT 1 FROM settings WHERE workspace_id = $1 AND key = 'setup.closed_at')
		RETURNING id`,
		u.WorkspaceID, u.Username, u.DisplayName, u.PasswordHash, RoleAdmin, u.CanCreateTopics, u.CreatedAt,
	).Scan(&u.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrConflict
	}
	if err == nil {
		u.Role = RoleAdmin
	}
	return err
}

// UserByID returns a user of the workspace.
func (s *SQLite) UserByID(ctx context.Context, workspaceID, id int64) (User, error) {
	return scanUser(s.reader.QueryRowContext(ctx,
		`SELECT `+userCols+` FROM users u WHERE u.workspace_id = $1 AND u.id = $2`, workspaceID, id))
}

// UserByName returns a user by (lowercase) username.
func (s *SQLite) UserByName(ctx context.Context, workspaceID int64, username string) (User, error) {
	return scanUser(s.reader.QueryRowContext(ctx,
		`SELECT `+userCols+` FROM users u WHERE u.workspace_id = $1 AND u.username = $2`,
		workspaceID, strings.ToLower(username)))
}

// ListUsers lists the workspace's users by username.
func (s *SQLite) ListUsers(ctx context.Context, workspaceID int64) ([]User, error) {
	rows, err := s.reader.QueryContext(ctx,
		`SELECT `+userCols+` FROM users u WHERE u.workspace_id = $1 ORDER BY u.username`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func userInTx(ctx context.Context, tx *sql.Tx, workspaceID, id int64) (User, error) {
	return scanUser(tx.QueryRowContext(ctx,
		`SELECT `+userCols+` FROM users u WHERE u.workspace_id = $1 AND u.id = $2`, workspaceID, id))
}

// otherActiveAdmins counts the active admins besides id.
func otherActiveAdmins(ctx context.Context, tx *sql.Tx, workspaceID, id int64) (int, error) {
	var n int
	err := tx.QueryRowContext(ctx, `SELECT count(*) FROM users
		WHERE workspace_id = $1 AND role = $2 AND disabled_at IS NULL AND id <> $3`,
		workspaceID, RoleAdmin, id).Scan(&n)
	return n, err
}

// UpdateUser applies c in a transaction that also checks the last-admin
// rule. Disabling a user also ends their sessions.
func (s *SQLite) UpdateUser(ctx context.Context, workspaceID, id int64, c UserChange) (User, error) {
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return User{}, err
	}
	defer func() { _ = tx.Rollback() }()
	u, err := userInTx(ctx, tx, workspaceID, id)
	if err != nil {
		return User{}, err
	}
	demoted := c.Role != nil && *c.Role != RoleAdmin
	disabled := c.DisabledAt != nil && *c.DisabledAt != 0
	if u.Role == RoleAdmin && u.Active() && (demoted || disabled) {
		n, err := otherActiveAdmins(ctx, tx, workspaceID, id)
		if err != nil {
			return User{}, err
		}
		if n == 0 {
			return User{}, ErrLastAdmin
		}
	}

	var a args
	var sets []string
	if c.DisplayName != nil {
		sets = append(sets, `display_name = `+a.add(*c.DisplayName))
	}
	if c.PasswordHash != nil {
		sets = append(sets, `password_hash = `+a.add(*c.PasswordHash))
	}
	if c.Role != nil {
		sets = append(sets, `role = `+a.add(*c.Role))
	}
	if c.CanCreateTopics != nil {
		sets = append(sets, `can_create_topics = `+a.add(*c.CanCreateTopics))
	}
	if c.DisabledAt != nil {
		sets = append(sets, `disabled_at = `+a.add(nullInt(*c.DisabledAt)))
	}
	if len(sets) > 0 {
		//nolint:gosec // G202: only fixed column names and $N placeholders are concatenated
		query := `UPDATE users SET ` + strings.Join(sets, ", ") + ` WHERE id = ` + a.add(id)
		if _, err := tx.ExecContext(ctx, query, a...); err != nil {
			return User{}, err
		}
	}
	if disabled {
		if err := endSessions(ctx, tx, id, ""); err != nil {
			return User{}, err
		}
	}
	if u, err = userInTx(ctx, tx, workspaceID, id); err != nil {
		return User{}, err
	}
	return u, tx.Commit()
}

// DeleteUser removes the user; foreign keys take their sessions, tokens and
// grants with them.
func (s *SQLite) DeleteUser(ctx context.Context, workspaceID, id int64) error {
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	u, err := userInTx(ctx, tx, workspaceID, id)
	if err != nil {
		return err
	}
	if u.Role == RoleAdmin && u.Active() {
		n, err := otherActiveAdmins(ctx, tx, workspaceID, id)
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrLastAdmin
		}
	}
	// Their files stay with their messages until they expire (the row's
	// user_id is cleared by the delete). What they hold stops counting
	// against "u<id>"; deleted:u<id> also keeps the id from being given
	// again (migration 0014 starts the sequence above it).
	if _, err := tx.ExecContext(ctx, `UPDATE attachments SET owner = 'deleted:' || owner WHERE user_id = $1`, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM users WHERE id = $1`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// CreateSession stores a new session, with its kind (when it has one),
// and the user's last sign-in time: a session is made only by signing in.
func (s *SQLite) CreateSession(ctx context.Context, ss Session) error {
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO sessions (id_hash, user_id, created_at, last_seen_at, expires_at, user_agent, ip)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		ss.IDHash, ss.UserID, ss.CreatedAt, ss.LastSeenAt, ss.ExpiresAt, ss.UserAgent, ss.IP); err != nil {
		return err
	}
	if ss.Kind != "" {
		if _, err := tx.ExecContext(ctx, `INSERT INTO session_state (id_hash, kind, last_active_at) VALUES ($1, $2, $3)`,
			ss.IDHash, ss.Kind, ss.LastActiveAt); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE users SET last_login_at = $1 WHERE id = $2`, ss.CreatedAt, ss.UserID); err != nil {
		return err
	}
	return tx.Commit()
}

// sessionCols are read from sessions s joined with session_state st. A
// session without a kind (made before 1.0.0-test.12) was last used when it
// was last seen.
const sessionCols = `s.id_hash, s.user_id, s.created_at, s.last_seen_at, s.expires_at, s.user_agent, s.ip,
	COALESCE(st.kind, ''), COALESCE(st.last_active_at, s.last_seen_at)`

func sessionDest(ss *Session) []any {
	return []any{&ss.IDHash, &ss.UserID, &ss.CreatedAt, &ss.LastSeenAt, &ss.ExpiresAt, &ss.UserAgent, &ss.IP,
		&ss.Kind, &ss.LastActiveAt}
}

// SessionByHash returns a session with its user.
func (s *SQLite) SessionByHash(ctx context.Context, idHash string) (Session, User, error) {
	var ss Session
	var u User
	dest := append(sessionDest(&ss), userDest(&u)...)
	err := s.reader.QueryRowContext(ctx, `
		SELECT `+sessionCols+`, `+userCols+`
		FROM sessions s LEFT JOIN session_state st ON st.id_hash = s.id_hash JOIN users u ON u.id = s.user_id
		WHERE s.id_hash = $1`, idHash).Scan(dest...)
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, User{}, ErrNotFound
	}
	return ss, u, err
}

// TouchSession records activity and moves the expiry.
func (s *SQLite) TouchSession(ctx context.Context, idHash string, lastSeen, expires int64) error {
	_, err := s.writer.ExecContext(ctx,
		`UPDATE sessions SET last_seen_at = $1, expires_at = $2 WHERE id_hash = $3`, lastSeen, expires, idHash)
	return err
}

// DeleteSession removes one session (logout).
func (s *SQLite) DeleteSession(ctx context.Context, idHash string) error {
	_, err := s.writer.ExecContext(ctx, `DELETE FROM sessions WHERE id_hash = $1`, idHash)
	return err
}

// DeleteUserSessions removes a user's sessions except keep, with their
// devices (the trigger of migration 0020) and the user's devices no session
// is known to have set up.
func (s *SQLite) DeleteUserSessions(ctx context.Context, userID int64, keep string) error {
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := endSessions(ctx, tx, userID, keep); err != nil {
		return err
	}
	return tx.Commit()
}

// endSessions removes a user's sessions except keep ("" for none) and the
// devices they set up, and the user's devices registered before
// 1.0.0-test.12, which any of those sessions could have set up.
func endSessions(ctx context.Context, tx *sql.Tx, userID int64, keep string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = $1 AND id_hash <> $2`, userID, keep); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM devices WHERE user_id = $1
		AND NOT EXISTS (SELECT 1 FROM device_sessions ds WHERE ds.device_id = devices.id)`, userID)
	return err
}

// DeleteExpiredSessions removes sessions that expired at or before now.
func (s *SQLite) DeleteExpiredSessions(ctx context.Context, now int64) (int64, error) {
	res, err := s.writer.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= $1`, now)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
