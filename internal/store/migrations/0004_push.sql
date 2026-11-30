-- SPDX-License-Identifier: AGPL-3.0-only
-- M4: web push devices, the delivery log, and per-topic push settings.

-- A browser (or, from release 2, a native app) that receives pushes.
CREATE TABLE devices (
    id                INTEGER PRIMARY KEY,
    workspace_id      INTEGER NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    user_id           INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    kind              TEXT    NOT NULL DEFAULT 'webpush' CHECK (kind IN ('webpush', 'native')),
    label             TEXT    NOT NULL DEFAULT '',
    user_agent        TEXT    NOT NULL DEFAULT '',
    platform          TEXT    NOT NULL DEFAULT '',
    installed         INTEGER NOT NULL DEFAULT 0,
    -- Scheme and host the device registered from: links in its
    -- notifications, and the VAPID subject.
    origin            TEXT    NOT NULL,
    push_endpoint     TEXT    NOT NULL UNIQUE,
    push_p256dh       TEXT    NOT NULL,
    push_auth         TEXT    NOT NULL,
    -- Release 2 (native apps): stays NULL for web push.
    device_public_key TEXT,
    -- not_installed is worked out in the browser and never stored.
    state             TEXT    NOT NULL DEFAULT 'waiting' CHECK (state IN ('receiving', 'waiting', 'failing')),
    state_reason      TEXT    NOT NULL DEFAULT '',
    created_at        INTEGER NOT NULL,
    last_seen_at      INTEGER NOT NULL,
    -- 0: never.
    last_sent_at      INTEGER NOT NULL DEFAULT 0,
    last_received_at  INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX devices_user ON devices (user_id);

-- One row per message per device: what was decided and what happened.
CREATE TABLE deliveries (
    id           INTEGER PRIMARY KEY,
    -- NULL for a test notification, which belongs to no message.
    message_seq  INTEGER REFERENCES messages (seq) ON DELETE CASCADE,
    device_id    INTEGER NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
    status       TEXT    NOT NULL CHECK (status IN ('queued', 'sent', 'received', 'skipped', 'failed')),
    -- Short fixed text ("muted", "push service refused: 410", ...).
    reason       TEXT    NOT NULL DEFAULT '',
    attempts     INTEGER NOT NULL DEFAULT 0,
    -- SHA-256 of the receipt token sent inside the encrypted push.
    receipt_hash TEXT UNIQUE,
    created_at   INTEGER NOT NULL,
    -- 0: not yet.
    sent_at      INTEGER NOT NULL DEFAULT 0,
    received_at  INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX deliveries_message ON deliveries (message_seq);
CREATE INDEX deliveries_device ON deliveries (device_id);
CREATE INDEX deliveries_queued ON deliveries (created_at) WHERE status = 'queued';

-- Per-topic push settings. muted_until: 0 not muted; MutedForever (year
-- 9999) until switched back on. min_priority: no push below it (a message
-- without a priority counts as 3).
ALTER TABLE subscriptions ADD COLUMN muted_until INTEGER NOT NULL DEFAULT 0;
ALTER TABLE subscriptions ADD COLUMN min_priority INTEGER NOT NULL DEFAULT 1 CHECK (min_priority BETWEEN 1 AND 5);
