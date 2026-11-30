-- SPDX-License-Identifier: AGPL-3.0-only
-- M1: only what core messaging uses. Every table carries workspace_id.

CREATE TABLE workspaces (
    id         INTEGER PRIMARY KEY,
    name       TEXT    NOT NULL UNIQUE,
    created_at INTEGER NOT NULL,
    plan       TEXT    NOT NULL DEFAULT ''
);

-- Self-hosted has exactly one workspace.
INSERT INTO workspaces (name, created_at, plan) VALUES ('default', CAST(strftime('%s', 'now') AS INTEGER), 'selfhosted');

CREATE TABLE topics (
    id             INTEGER PRIMARY KEY,
    workspace_id   INTEGER NOT NULL REFERENCES workspaces (id),
    name           TEXT    NOT NULL,
    display_name   TEXT    NOT NULL DEFAULT '',
    visibility     TEXT    NOT NULL DEFAULT 'private'
                   CHECK (visibility IN ('private', 'public_read', 'public_write', 'public')),
    retention_days INTEGER NOT NULL DEFAULT 30 CHECK (retention_days > 0),
    created_at     INTEGER NOT NULL
);

CREATE UNIQUE INDEX topics_workspace_name ON topics (workspace_id, lower(name));

CREATE TABLE messages (
    -- Insertion order: the replay tie-break when two messages share a second,
    -- and what since=<message id> compares against.
    seq          INTEGER PRIMARY KEY,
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
    deleted_at   INTEGER
);

CREATE INDEX messages_topic_time ON messages (topic_id, time);
CREATE INDEX messages_workspace_time ON messages (workspace_id, time);
CREATE INDEX messages_expires ON messages (expires);

CREATE TABLE settings (
    workspace_id INTEGER NOT NULL REFERENCES workspaces (id),
    key          TEXT    NOT NULL,
    value        TEXT    NOT NULL,
    PRIMARY KEY (workspace_id, key)
);
