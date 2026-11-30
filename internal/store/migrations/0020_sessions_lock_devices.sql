-- SPDX-License-Identifier: AGPL-3.0-only
-- SEC2: lock after inactivity, an absolute session lifetime (AUTH5), and a
-- device that lives and dies with the session that set it up (DEV1).
--
-- Tables of their own rather than new columns (as 0017 explains: SQLite
-- has no ADD COLUMN IF NOT EXISTS, and the newest migration must be safe
-- to run again).
--
-- session_state: what a session made from 1.0.0-test.12 on knows of
-- itself. kind is where it was made: an ordinary browser tab, a browser
-- the person said is a shared computer, or the installed app (the Home
-- Screen app, the installed app on Android and desktop). last_active_at is
-- the last time the person did something in the app (a click, a key, a
-- touch, opening it); the app's own background requests and its open
-- stream do not move it. A session without a row was made by an older
-- release: it is classified the first time the app uses it (auth package).
CREATE TABLE IF NOT EXISTS session_state (
    id_hash        TEXT    PRIMARY KEY REFERENCES sessions (id_hash) ON DELETE CASCADE ON UPDATE CASCADE,
    kind           TEXT    NOT NULL CHECK (kind IN ('browser', 'shared', 'installed')),
    last_active_at INTEGER NOT NULL
);

-- device_sessions: the session a device was registered from. When that
-- session ends (sign out, Sign out everywhere, a password change, an
-- admin ending it, the person disabled, the absolute lifetime), the
-- device goes with it: the trigger below removes it, and its deliveries
-- with it, before the session row goes. A lock is not an end: the device
-- keeps receiving. A device without a row was registered by an older
-- release; it is tied to a session when the app on it registers again,
-- and removed by Sign out everywhere, a password change or disabling.
CREATE TABLE IF NOT EXISTS device_sessions (
    device_id    INTEGER PRIMARY KEY REFERENCES devices (id) ON DELETE CASCADE,
    session_hash TEXT    NOT NULL REFERENCES sessions (id_hash) ON UPDATE CASCADE
);

CREATE INDEX IF NOT EXISTS device_sessions_session ON device_sessions (session_hash);

CREATE TRIGGER IF NOT EXISTS session_ends_its_devices BEFORE DELETE ON sessions
BEGIN
    DELETE FROM devices WHERE id IN (SELECT device_id FROM device_sessions WHERE session_hash = OLD.id_hash);
END;

-- sign_in_prefs: a person's own "Lock after", shorter than the server's
-- (seconds; no row or 0: the server's).
CREATE TABLE IF NOT EXISTS sign_in_prefs (
    user_id    INTEGER PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    lock_after INTEGER NOT NULL DEFAULT 0 CHECK (lock_after >= 0)
);
