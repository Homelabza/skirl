-- SPDX-License-Identifier: AGPL-3.0-only
-- SEC3, A2: a device keeps its history when its person signs out and in
-- again.
--
-- Since SEC2 (0020) a device goes with the session that set it up, so that
-- a signed-out browser gets nothing (DEV1). The browser keeps its push
-- subscription, and signing in again as the same person registers it
-- again: until now as a new, empty device ("waiting", build not reported,
-- last delivered never). Now what the server knew of it outlives the row:
--
-- device_histories: one per person and push subscription. endpoint_hash
-- and keys_hash are the hex SHA-256 of the subscription's endpoint and of
-- its keys (p256dh, a space, auth), never the endpoint or keys themselves:
-- a signed-out browser leaves nothing here a push could be sent with. The
-- rest is what the devices list shows: its name (renamed: the person chose
-- it), when it was first set up, last sent, last confirmed (a receipt), the
-- build that confirmed it, the build it last reported, and the last failure
-- worth asking for a fresh test about (SEC3 E3), with its reason. A
-- registration by the same person with the same endpoint and keys is the
-- same browser again: its new device row gets all of it back. Another
-- person never finds it: the key is (user_id, endpoint_hash).
--
-- device_links: the history of each device row. device_events: the last
-- few confirmations, failures, build changes and returns of each, shown
-- when its row is opened (the store keeps a few of each kind).
--
-- Tables of their own, as 0017 and 0020 explain: SQLite has no ADD COLUMN
-- IF NOT EXISTS, and the newest migration must be safe to run again.

CREATE TABLE IF NOT EXISTS device_histories (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id          INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    endpoint_hash    TEXT    NOT NULL,
    keys_hash        TEXT    NOT NULL,
    label            TEXT    NOT NULL DEFAULT '',
    renamed          INTEGER NOT NULL DEFAULT 0,
    created_at       INTEGER NOT NULL DEFAULT 0,
    last_sent_at     INTEGER NOT NULL DEFAULT 0,
    last_received_at INTEGER NOT NULL DEFAULT 0,
    confirmed_build  TEXT    NOT NULL DEFAULT '',
    worker_build     TEXT    NOT NULL DEFAULT '',
    worker_seen_at   INTEGER NOT NULL DEFAULT 0,
    failed_at        INTEGER NOT NULL DEFAULT 0,
    failed_reason    TEXT    NOT NULL DEFAULT '',
    UNIQUE (user_id, endpoint_hash)
);

CREATE TABLE IF NOT EXISTS device_links (
    device_id  INTEGER PRIMARY KEY REFERENCES devices (id) ON DELETE CASCADE,
    history_id INTEGER NOT NULL UNIQUE REFERENCES device_histories (id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS device_events (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    history_id INTEGER NOT NULL REFERENCES device_histories (id) ON DELETE CASCADE,
    at         INTEGER NOT NULL,
    kind       TEXT    NOT NULL CHECK (kind IN ('confirmed', 'failed', 'build', 'returned', 'new_subscription')),
    detail     TEXT    NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS device_events_history ON device_events (history_id, kind, at);

-- Whatever ends a device row (its session's end, Sign out everywhere, a
-- password change, the endpoint moving to another person), its history
-- keeps what the row knew. Removing a device on purpose removes its
-- history first (store.DeleteDevice), so this finds no link then.
CREATE TRIGGER IF NOT EXISTS device_keeps_its_history BEFORE DELETE ON devices
BEGIN
    UPDATE device_histories SET
        label            = OLD.label,
        created_at       = OLD.created_at,
        last_sent_at     = max(last_sent_at, OLD.last_sent_at),
        last_received_at = max(last_received_at, OLD.last_received_at),
        worker_build     = COALESCE((SELECT w.worker_build FROM device_workers w WHERE w.device_id = OLD.id AND w.worker_build <> ''), worker_build),
        worker_seen_at   = max(worker_seen_at, COALESCE((SELECT w.worker_seen_at FROM device_workers w WHERE w.device_id = OLD.id), 0))
    WHERE id = (SELECT l.history_id FROM device_links l WHERE l.device_id = OLD.id);
END;

-- The devices of before this migration get their history now. What
-- confirmed their last receipt is not known: the build they last reported
-- stands for it, so an upgrade asks no device for a test by itself. A name
-- other than the one the app gives a browser ("Chrome on macOS", "Skirl
-- app on iPhone": web/src/push/state.ts, deviceLabel) is the person's.
INSERT OR IGNORE INTO device_histories (user_id, endpoint_hash, keys_hash, label, renamed, created_at, last_sent_at, last_received_at,
                                        confirmed_build, worker_build, worker_seen_at)
SELECT d.user_id, skirl_sha256(d.push_endpoint), skirl_sha256(d.push_p256dh || ' ' || d.push_auth), d.label,
       CASE WHEN d.label = '' OR d.label IN ('Skirl app on iPhone', 'Skirl app on iPad')
                 OR d.label IN (SELECT b.column1 || ' on ' || d.platform FROM (VALUES ('Edge'), ('Firefox'), ('Samsung Internet'),
                                ('Chrome'), ('Safari'), ('Browser')) b) THEN 0 ELSE 1 END,
       d.created_at, d.last_sent_at, d.last_received_at, COALESCE(w.worker_build, ''), COALESCE(w.worker_build, ''),
       COALESCE(w.worker_seen_at, 0)
FROM devices d LEFT JOIN device_workers w ON w.device_id = d.id;

INSERT OR IGNORE INTO device_links (device_id, history_id)
SELECT d.id, h.id FROM devices d JOIN device_histories h ON h.user_id = d.user_id AND h.endpoint_hash = skirl_sha256(d.push_endpoint);
