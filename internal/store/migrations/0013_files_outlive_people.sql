-- SPDX-License-Identifier: AGPL-3.0-only
-- T3, item 13: a file belongs to its message and lives until its own
-- expiry. Deleting the person who sent it took the file with it (user_id
-- was ON DELETE CASCADE) and left their messages with dead links; now the
-- link to the person is cleared instead. SQLite cannot change a foreign
-- key in place, so the table is rebuilt with every row kept. No other
-- table refers to attachments.

CREATE TABLE attachments_new (
    id           TEXT    PRIMARY KEY,
    workspace_id INTEGER NOT NULL REFERENCES workspaces (id),
    message_id   TEXT    NOT NULL,
    cached       INTEGER NOT NULL DEFAULT 1,
    -- The visitor it counts against: u<user id>, or a<address prefix>;
    -- deleted:u<user id> once that person is deleted (it counts against
    -- nobody's allowance then, only the server's total).
    owner        TEXT    NOT NULL,
    user_id      INTEGER REFERENCES users (id) ON DELETE SET NULL,
    name         TEXT    NOT NULL,
    type         TEXT    NOT NULL,
    size         INTEGER NOT NULL,
    expires      INTEGER NOT NULL,
    created_at   INTEGER NOT NULL
);

INSERT INTO attachments_new (id, workspace_id, message_id, cached, owner, user_id, name, type, size, expires, created_at)
SELECT id, workspace_id, message_id, cached, owner, user_id, name, type, size, expires, created_at FROM attachments;

DROP TABLE attachments;
ALTER TABLE attachments_new RENAME TO attachments;

CREATE INDEX attachments_message ON attachments (message_id);
CREATE INDEX attachments_owner ON attachments (owner, expires);
CREATE INDEX attachments_expires ON attachments (expires);
