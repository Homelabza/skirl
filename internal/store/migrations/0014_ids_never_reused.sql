-- SPDX-License-Identifier: AGPL-3.0-only
-- T4, item 1: an id is never used twice. A plain INTEGER PRIMARY KEY is
-- the highest id plus one, so deleting the newest row handed its id to the
-- next row: a person added after one was deleted became them to whatever
-- still held the number (an open tab, a stream, a push waiting to retry),
-- and the next message after the newest went got its seq, so read state
-- counted it as read. AUTOINCREMENT never gives an id twice (it keeps the
-- highest in sqlite_sequence). SQLite cannot add it to a table, so every
-- table whose key SQLite generates is rebuilt as
-- https://www.sqlite.org/lang_altertable.html#otheralter says: every column
-- in its order, every row with its id, then the indexes and triggers.
-- migrate runs this with foreign keys off (dropping a table others refer
-- to would delete what refers to it) and checks them all before it commits.

CREATE TABLE workspaces_new (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    name       TEXT    NOT NULL UNIQUE,
    created_at INTEGER NOT NULL,
    plan       TEXT    NOT NULL DEFAULT ''
);
INSERT INTO workspaces_new (id, name, created_at, plan)
SELECT id, name, created_at, plan FROM workspaces;
DROP TABLE workspaces;
ALTER TABLE workspaces_new RENAME TO workspaces;

CREATE TABLE topics_new (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    workspace_id   INTEGER NOT NULL REFERENCES workspaces (id),
    name           TEXT    NOT NULL,
    display_name   TEXT    NOT NULL DEFAULT '',
    visibility     TEXT    NOT NULL DEFAULT 'private'
                   CHECK (visibility IN ('private', 'public_read', 'public_write', 'public')),
    retention_days INTEGER NOT NULL DEFAULT 30 CHECK (retention_days > 0),
    created_at     INTEGER NOT NULL,
    -- Who created the topic by publishing to it; deleting them keeps it.
    created_by     INTEGER REFERENCES users (id) ON DELETE SET NULL
);
INSERT INTO topics_new (id, workspace_id, name, display_name, visibility, retention_days, created_at, created_by)
SELECT id, workspace_id, name, display_name, visibility, retention_days, created_at, created_by FROM topics;
DROP TABLE topics;
ALTER TABLE topics_new RENAME TO topics;
CREATE UNIQUE INDEX topics_workspace_name ON topics (workspace_id, lower(name));

CREATE TABLE users_new (
    id                INTEGER PRIMARY KEY AUTOINCREMENT,
    workspace_id      INTEGER NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    -- [a-z0-9][a-z0-9_.-]{0,63}, stored lowercase (checked by the server).
    username          TEXT    NOT NULL,
    display_name      TEXT    NOT NULL DEFAULT '',
    -- Argon2id PHC string: $argon2id$v=19$m=...,t=...,p=...$salt$hash
    password_hash     TEXT    NOT NULL,
    role              TEXT    NOT NULL CHECK (role IN ('admin', 'member')),
    can_create_topics INTEGER NOT NULL DEFAULT 1,
    created_at        INTEGER NOT NULL,
    disabled_at       INTEGER,
    last_login_at     INTEGER NOT NULL DEFAULT 0
);
INSERT INTO users_new (id, workspace_id, username, display_name, password_hash, role, can_create_topics, created_at, disabled_at, last_login_at)
SELECT id, workspace_id, username, display_name, password_hash, role, can_create_topics, created_at, disabled_at, last_login_at FROM users;
DROP TABLE users;
ALTER TABLE users_new RENAME TO users;
CREATE UNIQUE INDEX users_workspace_username ON users (workspace_id, username);

CREATE TABLE tokens_new (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    workspace_id   INTEGER NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    user_id        INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name           TEXT    NOT NULL,
    -- SHA-256 of the whole token, hex.
    token_hash     TEXT    NOT NULL UNIQUE,
    -- The first characters after the prefix, for lists.
    display_prefix TEXT    NOT NULL,
    -- NULL: any topic the owner can use.
    scope_topic_id INTEGER REFERENCES topics (id) ON DELETE CASCADE,
    can_read       INTEGER NOT NULL,
    can_publish    INTEGER NOT NULL,
    expires_at     INTEGER,
    last_used_at   INTEGER,
    created_at     INTEGER NOT NULL,
    revoked_at     INTEGER,
    CHECK (can_read = 1 OR can_publish = 1)
);
INSERT INTO tokens_new (id, workspace_id, user_id, name, token_hash, display_prefix, scope_topic_id, can_read, can_publish, expires_at, last_used_at, created_at, revoked_at)
SELECT id, workspace_id, user_id, name, token_hash, display_prefix, scope_topic_id, can_read, can_publish, expires_at, last_used_at, created_at, revoked_at FROM tokens;
DROP TABLE tokens;
ALTER TABLE tokens_new RENAME TO tokens;
CREATE INDEX tokens_user ON tokens (user_id);

-- The search index's rowid is seq: no seq changes, and the copy fires no
-- trigger (messages_new has none), so the index stays as it is.
CREATE TABLE messages_new (
    -- Insertion order: the replay tie-break when two messages share a second,
    -- and what since=<message id> compares against.
    seq          INTEGER PRIMARY KEY AUTOINCREMENT,
    id           TEXT    NOT NULL UNIQUE,
    workspace_id INTEGER NOT NULL REFERENCES workspaces (id),
    topic_id     INTEGER NOT NULL REFERENCES topics (id) ON DELETE CASCADE,
    time         INTEGER NOT NULL,
    expires      INTEGER NOT NULL,
    sequence_id  TEXT    NOT NULL DEFAULT '',
    title        TEXT    NOT NULL DEFAULT '',
    body         TEXT    NOT NULL,
    -- NULL: the publisher did not set one (it counts as 3, but is not shown).
    priority     INTEGER CHECK (priority BETWEEN 1 AND 5),
    tags         TEXT    NOT NULL DEFAULT '[]',
    click        TEXT    NOT NULL DEFAULT '',
    icon         TEXT    NOT NULL DEFAULT '',
    actions      TEXT    NOT NULL DEFAULT '[]',
    markdown     INTEGER NOT NULL DEFAULT 0,
    sender_ip    TEXT    NOT NULL DEFAULT '',
    -- Bytes of the publisher-set fields; replays stop at 10 MB per topic.
    size         INTEGER NOT NULL DEFAULT 0,
    deleted_at   INTEGER,
    attachment   TEXT    NOT NULL DEFAULT '',
    -- 1 while it waits for its time; stored again with a new seq when due.
    scheduled    INTEGER NOT NULL DEFAULT 0,
    event        TEXT    NOT NULL DEFAULT 'message'
);
INSERT INTO messages_new (seq, id, workspace_id, topic_id, time, expires, sequence_id, title, body, priority, tags, click, icon,
                          actions, markdown, sender_ip, size, deleted_at, attachment, scheduled, event)
SELECT seq, id, workspace_id, topic_id, time, expires, sequence_id, title, body, priority, tags, click, icon,
       actions, markdown, sender_ip, size, deleted_at, attachment, scheduled, event FROM messages;
DROP TABLE messages;
ALTER TABLE messages_new RENAME TO messages;
CREATE INDEX messages_topic_time ON messages (topic_id, time);
CREATE INDEX messages_workspace_time ON messages (workspace_id, time);
CREATE INDEX messages_expires ON messages (expires);
CREATE INDEX messages_topic_seq ON messages (topic_id, seq, expires, priority, deleted_at);
CREATE INDEX messages_due ON messages (time) WHERE scheduled = 1;
CREATE INDEX messages_sequence ON messages (topic_id, sequence_id, seq);

CREATE TRIGGER messages_fts_insert AFTER INSERT ON messages BEGIN
    INSERT INTO messages_fts (rowid, title, body, tags)
    VALUES (new.seq, new.title, new.body,
            COALESCE((SELECT group_concat(value, ' ') FROM json_each(new.tags)), ''));
END;

CREATE TRIGGER messages_fts_delete AFTER DELETE ON messages BEGIN
    DELETE FROM messages_fts WHERE rowid = old.seq;
END;

CREATE TABLE devices_new (
    id                INTEGER PRIMARY KEY AUTOINCREMENT,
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
INSERT INTO devices_new (id, workspace_id, user_id, kind, label, user_agent, platform, installed, origin, push_endpoint, push_p256dh,
                         push_auth, device_public_key, state, state_reason, created_at, last_seen_at, last_sent_at, last_received_at)
SELECT id, workspace_id, user_id, kind, label, user_agent, platform, installed, origin, push_endpoint, push_p256dh,
       push_auth, device_public_key, state, state_reason, created_at, last_seen_at, last_sent_at, last_received_at FROM devices;
DROP TABLE devices;
ALTER TABLE devices_new RENAME TO devices;
CREATE INDEX devices_user ON devices (user_id);

CREATE TABLE deliveries_new (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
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
INSERT INTO deliveries_new (id, message_seq, device_id, status, reason, attempts, receipt_hash, created_at, sent_at, received_at)
SELECT id, message_seq, device_id, status, reason, attempts, receipt_hash, created_at, sent_at, received_at FROM deliveries;
DROP TABLE deliveries;
ALTER TABLE deliveries_new RENAME TO deliveries;
CREATE INDEX deliveries_message ON deliveries (message_seq);
CREATE INDEX deliveries_device ON deliveries (device_id);
CREATE INDEX deliveries_queued ON deliveries (created_at) WHERE status = 'queued';

CREATE TABLE captured_bodies_new (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    topic_id     INTEGER NOT NULL REFERENCES topics (id) ON DELETE CASCADE,
    received_at  INTEGER NOT NULL,
    content_type TEXT    NOT NULL DEFAULT '',
    body         BLOB    NOT NULL
);
INSERT INTO captured_bodies_new (id, topic_id, received_at, content_type, body)
SELECT id, topic_id, received_at, content_type, body FROM captured_bodies;
DROP TABLE captured_bodies;
ALTER TABLE captured_bodies_new RENAME TO captured_bodies;
CREATE INDEX captured_bodies_topic ON captured_bodies (topic_id, id);

-- The copies left each table's highest id in sqlite_sequence. Ids given
-- before and deleted since are not in the tables any more; two places
-- still name some, and the sequence starts above them too: a deleted
-- person's files (owner deleted:u<id>, T3) and read state (read_through_seq
-- stays at the seq of a newest message that went).
DELETE FROM sqlite_sequence WHERE name IN ('users', 'messages');
INSERT INTO sqlite_sequence (name, seq) VALUES
    ('users', max(COALESCE((SELECT max(id) FROM users), 0),
                  COALESCE((SELECT max(CAST(substr(owner, 10) AS INTEGER)) FROM attachments WHERE owner GLOB 'deleted:u[0-9]*'), 0))),
    ('messages', max(COALESCE((SELECT max(seq) FROM messages), 0),
                     COALESCE((SELECT max(read_through_seq) FROM subscriptions
                               WHERE read_through_seq <= COALESCE((SELECT max(seq) FROM messages), 0) + 1000000000), 0)));
-- A read-through more than a billion above the newest seq cannot come
-- from messages that went: test.8's Mark all read took any number. It is
-- left out of the seed, so a planted value cannot push seq past what the
-- web app reads exactly (2^53) or past what SQLite can count to.
