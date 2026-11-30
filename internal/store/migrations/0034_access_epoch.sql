-- SPDX-License-Identifier: AGPL-3.0-only
-- SEC3, AUTHZ4: an open stream ends at once when the access it relies on
-- is taken away, whoever takes it away: this server, or the skirl commands
-- writing the database from another process while the server runs.
--
-- access_epoch holds one number. The triggers below raise it whenever a
-- change may take access away from someone, in the same transaction as
-- the change:
--   - a person disabled, deleted, given a new password, made a member, or
--     changed in any other way than a sign-in being recorded;
--   - a session ended, given a new id or an earlier end, or its kind
--     changed (a shared computer locks sooner);
--   - a token revoked, deleted, given another end, scope or rights
--     (rotation revokes the old one);
--   - a grant changed or removed;
--   - a topic deleted, renamed, made less open or given another manager;
--   - a "Lock after" set: the server's (settings signin.*), or a person's
--     made shorter.
-- What happens on every request (a token's or session's use, a sign-in)
-- and what a member may change at will without taking anything away (a
-- token's or a topic's name) leaves it, so no one can make every stream
-- check itself again and again for nothing.
-- The server reads the number before it delivers a message to any open
-- stream, and whenever the database changes (PRAGMA data_version, four
-- times a second); when it has moved, every open stream checks its caller
-- again before it delivers anything more (internal/api/streams_access.go).
--
-- The triggers are the one place that has to know, so any code in any
-- process that writes these tables is covered. A table or column added
-- later that gives access needs its trigger here (in a new migration);
-- TestAccessEpochCoversEveryTable fails for one nobody has classified.
--
-- One row and no key: nothing refers to it. Safe to run again (IF NOT
-- EXISTS, and the row is added only to an empty table), as the newest
-- migration must be.

CREATE TABLE IF NOT EXISTS access_epoch (
    n INTEGER NOT NULL
);

INSERT INTO access_epoch (n) SELECT 0 WHERE NOT EXISTS (SELECT 1 FROM access_epoch);

-- users: last_login_at alone is a sign-in being recorded.
CREATE TRIGGER IF NOT EXISTS access_users_update AFTER UPDATE ON users
WHEN OLD.last_login_at IS NEW.last_login_at
  OR OLD.disabled_at IS NOT NEW.disabled_at
  OR OLD.password_hash IS NOT NEW.password_hash
  OR OLD.role IS NOT NEW.role
  OR OLD.can_create_topics IS NOT NEW.can_create_topics
  OR OLD.workspace_id IS NOT NEW.workspace_id
BEGIN
    UPDATE access_epoch SET n = n + 1;
END;

CREATE TRIGGER IF NOT EXISTS access_users_delete AFTER DELETE ON users
BEGIN
    UPDATE access_epoch SET n = n + 1;
END;

-- sessions: last_seen_at moves with use, and expires_at moves later for
-- the installed app; neither takes anything away.
CREATE TRIGGER IF NOT EXISTS access_sessions_update AFTER UPDATE ON sessions
WHEN OLD.id_hash IS NOT NEW.id_hash
  OR OLD.user_id IS NOT NEW.user_id
  OR NEW.expires_at < OLD.expires_at
BEGIN
    UPDATE access_epoch SET n = n + 1;
END;

CREATE TRIGGER IF NOT EXISTS access_sessions_delete AFTER DELETE ON sessions
BEGIN
    UPDATE access_epoch SET n = n + 1;
END;

-- session_state: last_active_at moves with use (later is never less). A
-- new row is a sign-in, or a session from before 1.0.0-test.12 getting
-- its kind; the second also sets its end, which the sessions trigger
-- sees when it is earlier (a shared computer).
CREATE TRIGGER IF NOT EXISTS access_session_state_update AFTER UPDATE ON session_state
WHEN OLD.kind IS NOT NEW.kind
  OR OLD.id_hash IS NOT NEW.id_hash
  OR NEW.last_active_at < OLD.last_active_at
BEGIN
    UPDATE access_epoch SET n = n + 1;
END;

-- tokens: what a token may do and for whom. Its last use and its name
-- take nothing away (a member may rename theirs as often as they like).
CREATE TRIGGER IF NOT EXISTS access_tokens_update AFTER UPDATE ON tokens
WHEN OLD.revoked_at IS NOT NEW.revoked_at
  OR OLD.expires_at IS NOT NEW.expires_at
  OR OLD.can_read IS NOT NEW.can_read
  OR OLD.can_publish IS NOT NEW.can_publish
  OR OLD.scope_topic_id IS NOT NEW.scope_topic_id
  OR OLD.token_hash IS NOT NEW.token_hash
  OR OLD.user_id IS NOT NEW.user_id
  OR OLD.workspace_id IS NOT NEW.workspace_id
BEGIN
    UPDATE access_epoch SET n = n + 1;
END;

CREATE TRIGGER IF NOT EXISTS access_tokens_delete AFTER DELETE ON tokens
BEGIN
    UPDATE access_epoch SET n = n + 1;
END;

CREATE TRIGGER IF NOT EXISTS access_topic_access_update AFTER UPDATE ON topic_access
BEGIN
    UPDATE access_epoch SET n = n + 1;
END;

CREATE TRIGGER IF NOT EXISTS access_topic_access_delete AFTER DELETE ON topic_access
BEGIN
    UPDATE access_epoch SET n = n + 1;
END;

-- topics: who may read it without a grant, its name (streams name their
-- topics), and who runs it. Its display name and how long it keeps
-- messages take nothing away.
CREATE TRIGGER IF NOT EXISTS access_topics_update AFTER UPDATE ON topics
WHEN OLD.visibility IS NOT NEW.visibility
  OR OLD.name IS NOT NEW.name
  OR OLD.created_by IS NOT NEW.created_by
  OR OLD.workspace_id IS NOT NEW.workspace_id
  OR OLD.id IS NOT NEW.id
BEGIN
    UPDATE access_epoch SET n = n + 1;
END;

CREATE TRIGGER IF NOT EXISTS access_topics_delete AFTER DELETE ON topics
BEGIN
    UPDATE access_epoch SET n = n + 1;
END;

-- A person's own "Lock after" (0: the server's): a new or shorter one
-- locks sooner; a longer one takes nothing away.
CREATE TRIGGER IF NOT EXISTS access_sign_in_prefs_insert AFTER INSERT ON sign_in_prefs
WHEN NEW.lock_after > 0
BEGIN
    UPDATE access_epoch SET n = n + 1;
END;

CREATE TRIGGER IF NOT EXISTS access_sign_in_prefs_update AFTER UPDATE ON sign_in_prefs
WHEN (NEW.lock_after > 0 AND (OLD.lock_after = 0 OR NEW.lock_after < OLD.lock_after))
  OR OLD.user_id IS NOT NEW.user_id
BEGIN
    UPDATE access_epoch SET n = n + 1;
END;

-- The server's sign-in settings (the "Lock after" every session follows).
CREATE TRIGGER IF NOT EXISTS access_settings_insert AFTER INSERT ON settings
WHEN substr(NEW.key, 1, 7) = 'signin.'
BEGIN
    UPDATE access_epoch SET n = n + 1;
END;

CREATE TRIGGER IF NOT EXISTS access_settings_update AFTER UPDATE ON settings
WHEN (substr(NEW.key, 1, 7) = 'signin.' OR substr(OLD.key, 1, 7) = 'signin.') AND OLD.value IS NOT NEW.value
BEGIN
    UPDATE access_epoch SET n = n + 1;
END;

CREATE TRIGGER IF NOT EXISTS access_settings_delete AFTER DELETE ON settings
WHEN substr(OLD.key, 1, 7) = 'signin.'
BEGIN
    UPDATE access_epoch SET n = n + 1;
END;
