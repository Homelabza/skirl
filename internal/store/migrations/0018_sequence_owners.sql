-- SPDX-License-Identifier: AGPL-3.0-only
-- SEC2, AUTHZ2: a sequence belongs to the sender of its first message, so
-- another sender's update, clear or delete under the same sequence id does
-- not touch it (internal/api/sequence_owner.go). A message sent without a
-- sequence id is a sequence of its own (its id), so every message has one.
--
-- kind is who sent the first message: 'token' (token_id, and user_id the
-- token's person), 'user' (a person signed in or with a password), or
-- 'anonymous' (no credentials, on a topic anyone may send to: shared by
-- every sender, as in ntfy). 'unknown' is a sequence stored before this
-- migration, whose sender nobody recorded: only the topic's managers and
-- admins may act on it. salt makes the ids of other senders' separate
-- sequences unguessable. The row is kept while anything of the sequence
-- may be stored (expires: the latest expiry of its rows), so its owner can
-- send it again after a delete.
--
-- A table of its own, not columns of messages: SQLite has no ADD COLUMN IF
-- NOT EXISTS, and the newest migration must be safe to run again on a
-- database that has it (internal/backup's TestPreMigrationCopyRestores).
-- user_id and token_id are never reused (0014), so they need no foreign key.

CREATE TABLE IF NOT EXISTS sequence_owners (
    topic_id    INTEGER NOT NULL REFERENCES topics (id) ON DELETE CASCADE,
    sequence_id TEXT    NOT NULL,
    kind        TEXT    NOT NULL CHECK (kind IN ('token', 'user', 'anonymous', 'unknown')),
    user_id     INTEGER NOT NULL DEFAULT 0,
    token_id    INTEGER NOT NULL DEFAULT 0,
    salt        TEXT    NOT NULL,
    expires     INTEGER NOT NULL,
    PRIMARY KEY (topic_id, sequence_id)
);

CREATE INDEX IF NOT EXISTS sequence_owners_expires ON sequence_owners (expires);
CREATE INDEX IF NOT EXISTS sequence_owners_token ON sequence_owners (token_id) WHERE token_id != 0;

-- Every sequence with a message already stored is nobody's: its sender is
-- not known, and guessing (the first to use it after the upgrade) would
-- hand it to whoever is quickest. Nothing is refused because of it: another
-- sender's update makes a sequence of its own. One whose messages were all
-- deleted before (only its clear or delete is left) is free again.
INSERT OR IGNORE INTO sequence_owners (topic_id, sequence_id, kind, salt, expires)
SELECT topic_id, CASE WHEN sequence_id = '' THEN id ELSE sequence_id END, 'unknown', lower(hex(randomblob(8))), max(expires)
FROM messages
WHERE event = 'message'
GROUP BY 1, 2;
