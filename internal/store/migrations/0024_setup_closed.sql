-- SPDX-License-Identifier: AGPL-3.0-only
-- SEC2, AUTH4: the setup wizard's first step makes the first admin, with
-- the setup token, and it is closed for good once anyone has an account.
-- The database records that itself: the first account of a workspace,
-- however it is made (the wizard, skirl user add, a restore), sets
-- settings.setup.closed_at (Unix seconds) in the same statement, and
-- nothing removes it. So even deleting every account later cannot open
-- the step again to whoever reaches the server first; the first admin is
-- then made on the machine (skirl user add --admin).
--
-- CreateFirstAdmin refuses once the row exists. An install that already
-- has accounts gets the row now. Safe to run again on a database that has
-- it (internal/store's TestNewestMigrationRunsTwice).

CREATE TRIGGER IF NOT EXISTS users_close_setup AFTER INSERT ON users
BEGIN
    INSERT INTO settings (workspace_id, key, value)
    SELECT NEW.workspace_id, 'setup.closed_at', CAST(strftime('%s', 'now') AS TEXT)
    WHERE NOT EXISTS (SELECT 1 FROM settings WHERE workspace_id = NEW.workspace_id AND key = 'setup.closed_at');
END;

INSERT INTO settings (workspace_id, key, value)
SELECT DISTINCT u.workspace_id, 'setup.closed_at', CAST(strftime('%s', 'now') AS TEXT)
FROM users u
WHERE NOT EXISTS (SELECT 1 FROM settings s WHERE s.workspace_id = u.workspace_id AND s.key = 'setup.closed_at');
