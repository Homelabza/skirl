-- SPDX-License-Identifier: AGPL-3.0-only
-- M5: what each user's browsers can do about notifications, for the
-- Diagnostics page's "who is not receiving". The web app reports it once
-- per start (POST /api/v1/clients/seen).

CREATE TABLE client_seen (
    workspace_id INTEGER NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    user_id      INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    -- "<browser> on <os>", as the web app names it ("Safari on iOS").
    platform     TEXT    NOT NULL,
    -- 1: opened from the Home Screen or as an installed app.
    installed    INTEGER NOT NULL,
    push         TEXT    NOT NULL
                 CHECK (push IN ('on', 'off', 'blocked', 'unsupported', 'not_installed', 'insecure')),
    seen_at      INTEGER NOT NULL,
    PRIMARY KEY (user_id, platform, installed)
);
