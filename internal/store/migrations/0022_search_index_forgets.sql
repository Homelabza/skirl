-- SPDX-License-Identifier: AGPL-3.0-only
-- SEC2, DATA1 and INPUT3: the search index, made again.
--
-- DATA1. messages_fts was contentless with contentless_delete = 1: a
-- delete only added a tombstone, and the deleted message's words stayed in
-- the index's pages until FTS5 happened to merge them, so the database file
-- and every backup made afterwards (VACUUM INTO copies the index) still
-- held them. Now it is a plain contentless table with FTS5's secure-delete
-- option on: a delete is FTS5's 'delete' command with the values that were
-- indexed, and secure-delete removes those entries from the index at once,
-- in the same transaction as the message ("full-text entries are actually
-- removed from the database when existing FTS5 table rows are updated or
-- deleted", https://www.sqlite.org/fts5.html#the_secure_delete_configuration_option;
-- tombstones: https://www.sqlite.org/fts5.html#the_deletemerge_configuration_option).
-- The writer connection also has PRAGMA secure_delete on, so the pages an
-- index entry or a message row leaves are overwritten with zeros
-- (https://www.sqlite.org/pragma.html#pragma_secure_delete).
--
-- secure-delete needs the exact values that were indexed. Messages are
-- never changed after they are stored, and the triggers below compute both
-- from the row, the same way; an UPDATE of an indexed column, should one
-- ever be written, re-indexes the row.
--
-- INPUT3. The topic column holds one token per message, 't' and its
-- topic's id, so a search can ask FTS5 for the caller's topics only
-- (topic : "t12" OR ...) and costs what those topics hold, not what the
-- whole server holds. The searcher's words are matched in the other three
-- columns only ({title body tags} : ...), so no word can match a topic
-- token. The last word is a prefix ("d" finds "disk"): FTS5 reads every
-- term that starts with it, all topics' entries, before it can keep the
-- caller's. prefix = '1' keeps an index of first letters, so the one-letter
-- search every typed search starts with is one term, not all of them
-- (https://www.sqlite.org/fts5.html#prefix_indexes). Longer prefixes still
-- read their terms' entries: a cost that grows with the server, about 13 ms
-- for a word in each of 200,000 messages, which the search's time bound
-- and the searches-at-once limit (internal/api) keep in check.
--
-- Dropping the old index frees its pages; with secure_delete on they are
-- zeroed. The rebuild below reads every stored message once (about a
-- second for 200,000 messages).

DROP TRIGGER IF EXISTS messages_fts_insert;
DROP TRIGGER IF EXISTS messages_fts_delete;
DROP TRIGGER IF EXISTS messages_fts_update;
DROP TABLE IF EXISTS messages_fts;

CREATE VIRTUAL TABLE messages_fts USING fts5 (
    title, body, tags, topic,
    content = '',
    prefix = '1',
    tokenize = 'unicode61 remove_diacritics 2'
);

INSERT INTO messages_fts (messages_fts, rank) VALUES ('secure-delete', 1);

CREATE TRIGGER messages_fts_insert AFTER INSERT ON messages BEGIN
    INSERT INTO messages_fts (rowid, title, body, tags, topic)
    VALUES (new.seq, new.title, new.body,
            COALESCE((SELECT group_concat(value, ' ') FROM json_each(new.tags)), ''),
            't' || new.topic_id);
END;

CREATE TRIGGER messages_fts_delete AFTER DELETE ON messages BEGIN
    INSERT INTO messages_fts (messages_fts, rowid, title, body, tags, topic)
    VALUES ('delete', old.seq, old.title, old.body,
            COALESCE((SELECT group_concat(value, ' ') FROM json_each(old.tags)), ''),
            't' || old.topic_id);
END;

CREATE TRIGGER messages_fts_update AFTER UPDATE OF title, body, tags, topic_id ON messages BEGIN
    INSERT INTO messages_fts (messages_fts, rowid, title, body, tags, topic)
    VALUES ('delete', old.seq, old.title, old.body,
            COALESCE((SELECT group_concat(value, ' ') FROM json_each(old.tags)), ''),
            't' || old.topic_id);
    INSERT INTO messages_fts (rowid, title, body, tags, topic)
    VALUES (new.seq, new.title, new.body,
            COALESCE((SELECT group_concat(value, ' ') FROM json_each(new.tags)), ''),
            't' || new.topic_id);
END;

INSERT INTO messages_fts (rowid, title, body, tags, topic)
SELECT seq, title, body, COALESCE((SELECT group_concat(value, ' ') FROM json_each(messages.tags)), ''), 't' || topic_id
FROM messages;
