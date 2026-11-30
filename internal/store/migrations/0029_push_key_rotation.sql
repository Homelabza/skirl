-- SPDX-License-Identifier: AGPL-3.0-only
-- SEC3, DEV3: the push key pair (VAPID) can be replaced.
--
-- A browser's push subscription is made with the server's public key, and
-- a push service takes a push for it only when it is signed with the
-- private key of that pair. Replacing the pair (after a leak of the
-- database or a backup, which hold it) is safe only if Skirl knows which
-- key each device's subscription was made with: it signs with that one
-- until the device has made a new subscription with the new key (the next
-- push asks its service worker to, and opening Skirl on it does), then the
-- old pair goes from the settings.
--
-- device_push_keys: the public key each device's subscription was made
-- with. The devices of before this migration were made with the pair the
-- settings hold now.

CREATE TABLE IF NOT EXISTS device_push_keys (
    device_id  INTEGER PRIMARY KEY REFERENCES devices (id) ON DELETE CASCADE,
    public_key TEXT    NOT NULL
);

CREATE INDEX IF NOT EXISTS device_push_keys_key ON device_push_keys (public_key);

INSERT OR IGNORE INTO device_push_keys (device_id, public_key)
SELECT d.id, s.value FROM devices d JOIN settings s ON s.workspace_id = d.workspace_id AND s.key = 'push.vapid_public';
