-- SPDX-License-Identifier: AGPL-3.0-only
-- M6b, section 1: attachments. A message carries what its JSON shows
-- (name, type, size, expiry, and either a file of Skirl's or a link to one
-- elsewhere). Files Skirl stores have a row here as well: who uploaded it
-- (for the per-visitor total) and when it goes. A row whose message is gone
-- is an orphan the hourly job removes, with its file.

ALTER TABLE messages ADD COLUMN attachment TEXT NOT NULL DEFAULT '';

CREATE TABLE attachments (
    -- 32 characters of base32, 160 random bits: the name in /file/ and on disk.
    id           TEXT    PRIMARY KEY,
    workspace_id INTEGER NOT NULL REFERENCES workspaces (id),
    message_id   TEXT    NOT NULL,
    -- 0 when the message was sent with Cache: no and is not stored.
    cached       INTEGER NOT NULL DEFAULT 1,
    -- The visitor it counts against: u<user id>, or a<address prefix>.
    owner        TEXT    NOT NULL,
    user_id      INTEGER REFERENCES users (id) ON DELETE CASCADE,
    name         TEXT    NOT NULL,
    type         TEXT    NOT NULL,
    size         INTEGER NOT NULL,
    expires      INTEGER NOT NULL,
    created_at   INTEGER NOT NULL
);

CREATE INDEX attachments_message ON attachments (message_id);
CREATE INDEX attachments_owner ON attachments (owner, expires);
CREATE INDEX attachments_expires ON attachments (expires);
