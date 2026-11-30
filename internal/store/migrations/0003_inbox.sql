-- SPDX-License-Identifier: AGPL-3.0-only
-- M3: inbox subscriptions, read state and full-text search.

-- A subscription puts a topic in a user's inbox. read_through_seq is the
-- high-water mark: messages at or below it are read unless a read_marks row
-- says otherwise.
CREATE TABLE subscriptions (
    user_id          INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    topic_id         INTEGER NOT NULL REFERENCES topics (id) ON DELETE CASCADE,
    read_through_seq INTEGER NOT NULL DEFAULT 0,
    created_at       INTEGER NOT NULL,
    PRIMARY KEY (user_id, topic_id)
);

CREATE INDEX subscriptions_topic ON subscriptions (topic_id);

-- Exceptions to the high-water mark: a message read above it, or marked
-- unread below it.
CREATE TABLE read_marks (
    user_id     INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    message_seq INTEGER NOT NULL REFERENCES messages (seq) ON DELETE CASCADE,
    read        INTEGER NOT NULL,
    PRIMARY KEY (user_id, message_seq)
);

-- Deleting an expired message looks its marks up by message.
CREATE INDEX read_marks_message ON read_marks (message_seq);

-- The inbox lists each topic newest first and counts what is above the
-- high-water mark. The other columns make both index-only.
CREATE INDEX messages_topic_seq ON messages (topic_id, seq, expires, priority, deleted_at);

-- Full-text search on title, body and tags (joined by spaces). Contentless:
-- the text stays in messages; rowid is messages.seq.
CREATE VIRTUAL TABLE messages_fts USING fts5 (
    title, body, tags,
    content = '',
    contentless_delete = 1,
    tokenize = 'unicode61 remove_diacritics 2'
);

CREATE TRIGGER messages_fts_insert AFTER INSERT ON messages BEGIN
    INSERT INTO messages_fts (rowid, title, body, tags)
    VALUES (new.seq, new.title, new.body,
            COALESCE((SELECT group_concat(value, ' ') FROM json_each(new.tags)), ''));
END;

CREATE TRIGGER messages_fts_delete AFTER DELETE ON messages BEGIN
    DELETE FROM messages_fts WHERE rowid = old.seq;
END;

INSERT INTO messages_fts (rowid, title, body, tags)
SELECT seq, title, body, COALESCE((SELECT group_concat(value, ' ') FROM json_each(messages.tags)), '')
FROM messages;

-- Everyone who can read a topic through a grant already has it in their
-- inbox, with what is stored now counted as read.
INSERT INTO subscriptions (user_id, topic_id, read_through_seq, created_at)
SELECT a.user_id, a.topic_id,
       COALESCE((SELECT MAX(m.seq) FROM messages m WHERE m.topic_id = a.topic_id), 0),
       CAST(strftime('%s', 'now') AS INTEGER)
FROM topic_access a
WHERE a.can_read = 1;
