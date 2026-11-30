-- SPDX-License-Identifier: AGPL-3.0-only
-- M6a: when each person last signed in, for the admin's People list.
-- Sessions go when they end, so they cannot answer it later.

ALTER TABLE users ADD COLUMN last_login_at INTEGER NOT NULL DEFAULT 0;
