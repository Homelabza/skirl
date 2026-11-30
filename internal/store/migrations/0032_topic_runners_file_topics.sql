-- SPDX-License-Identifier: AGPL-3.0-only
-- SEC3: who runs a topic (AUTHZ5, AUTHZ6), and which topic a file is of
-- (AUTHZ7). Safe to run again on a database that has it (internal/store's
-- TestNewestMigrationRunsTwice).
--
-- AUTHZ5: a topic's creator runs it (its Access and Settings tabs,
-- "Listen for a real message", any of its messages) until an admin removes
-- them from it. A row here is a topic whose creator an admin removed: from
-- then on only admins run it, whatever access the creator is given again.
-- topics.created_by is kept, so the admin pages still say who made it.
CREATE TABLE IF NOT EXISTS topics_taken_over (
    topic_id INTEGER PRIMARY KEY REFERENCES topics (id) ON DELETE CASCADE,
    taken_at INTEGER NOT NULL,
    taken_by INTEGER NOT NULL DEFAULT 0
);

-- AUTHZ7: the topic of each stored file, so /file/<id> can ask whether
-- the person using the link may read that topic now. A file of a stored
-- message finds its topic through the message too; this row is what a
-- file of a message sent with "Cache: no" (never stored) has. A file
-- stored before this migration without a stored message has neither, and
-- only admins may download it until it expires.
CREATE TABLE IF NOT EXISTS attachment_topics (
    file_id  TEXT    PRIMARY KEY REFERENCES attachments (id) ON DELETE CASCADE,
    topic_id INTEGER NOT NULL REFERENCES topics (id) ON DELETE CASCADE
);

-- AUTHZ6: an admin's token or password sends to a topic someone else runs
-- (a member who made it) only when the admin is on its Access tab with
-- Send, or with a token limited to that topic. An admin whose scripts
-- already send to such a topic (the sequences 1.0.0-test.12 recorded, of
-- messages still kept) keeps sending there: they get Send on it.
INSERT INTO topic_access (topic_id, user_id, can_read, can_publish)
SELECT DISTINCT so.topic_id, so.user_id, 0, 1
FROM sequence_owners so
JOIN users a ON a.id = so.user_id AND a.role = 'admin'
JOIN topics t ON t.id = so.topic_id
JOIN users c ON c.id = t.created_by AND c.role <> 'admin'
WHERE so.kind IN ('token', 'user') AND so.user_id <> t.created_by
  AND NOT EXISTS (SELECT 1 FROM topics_taken_over k WHERE k.topic_id = t.id)
ON CONFLICT (topic_id, user_id) DO UPDATE SET can_publish = 1;
