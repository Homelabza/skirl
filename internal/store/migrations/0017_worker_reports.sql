-- SPDX-License-Identifier: AGPL-3.0-only
-- T5, section 2: what a device's service worker reports of itself. A
-- receipt may say which build of the worker sent it, and a step of the
-- worker's push handler that failed is reported beside the receipt
-- (POST /api/v1/receipts/{token}/failure): the step, the error's name and
-- a short message, never anything the notification said.
--
-- device_workers holds, per device, the build it last reported and when,
-- and the last step that failed; delivery_handlers, per delivery, the
-- newest step that failed. Each row goes with its device or delivery.
--
-- These are tables of their own, keyed by the device's and the delivery's
-- id (as quiet_hours is by the user's), rather than new columns of
-- devices and deliveries: SQLite has no ADD COLUMN IF NOT EXISTS, and the
-- newest migration must be safe to run again on a database that has it
-- (internal/backup's TestPreMigrationCopyRestores does that). Nor does
-- either big table have to be rebuilt.

CREATE TABLE IF NOT EXISTS device_workers (
    device_id          INTEGER PRIMARY KEY REFERENCES devices (id) ON DELETE CASCADE,
    worker_build       TEXT    NOT NULL DEFAULT '',
    worker_seen_at     INTEGER NOT NULL DEFAULT 0,
    last_error_step    TEXT    NOT NULL DEFAULT '',
    last_error         TEXT    NOT NULL DEFAULT '',
    last_error_message TEXT    NOT NULL DEFAULT '',
    last_error_at      INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS delivery_handlers (
    delivery_id     INTEGER PRIMARY KEY REFERENCES deliveries (id) ON DELETE CASCADE,
    handler_step    TEXT    NOT NULL,
    handler_error   TEXT    NOT NULL,
    handler_message TEXT    NOT NULL,
    handler_at      INTEGER NOT NULL
);
