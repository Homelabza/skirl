-- SPDX-License-Identifier: AGPL-3.0-only
-- M2: users, browser sessions, access tokens and per-topic grants.

CREATE TABLE users (
    id                INTEGER PRIMARY KEY,
    workspace_id      INTEGER NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    -- [a-z0-9][a-z0-9_.-]{0,63}, stored lowercase (checked by the server).
    username          TEXT    NOT NULL,
    display_name      TEXT    NOT NULL DEFAULT '',
    -- Argon2id PHC string: $argon2id$v=19$m=...,t=...,p=...$salt$hash
    password_hash     TEXT    NOT NULL,
    role              TEXT    NOT NULL CHECK (role IN ('admin', 'member')),
    can_create_topics INTEGER NOT NULL DEFAULT 1,
    created_at        INTEGER NOT NULL,
    disabled_at       INTEGER
);

CREATE UNIQUE INDEX users_workspace_username ON users (workspace_id, username);

CREATE TABLE sessions (
    -- SHA-256 of the session id, hex. The id itself is only in the cookie.
    id_hash      TEXT    PRIMARY KEY,
    user_id      INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at   INTEGER NOT NULL,
    last_seen_at INTEGER NOT NULL,
    expires_at   INTEGER NOT NULL,
    user_agent   TEXT    NOT NULL DEFAULT '',
    ip           TEXT    NOT NULL DEFAULT ''
);

CREATE INDEX sessions_user ON sessions (user_id);
CREATE INDEX sessions_expires ON sessions (expires_at);

CREATE TABLE tokens (
    id             INTEGER PRIMARY KEY,
    workspace_id   INTEGER NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    user_id        INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name           TEXT    NOT NULL,
    -- SHA-256 of the whole token (skl_...), hex.
    token_hash     TEXT    NOT NULL UNIQUE,
    -- The first 8 characters after skl_, for lists.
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

CREATE INDEX tokens_user ON tokens (user_id);

CREATE TABLE topic_access (
    topic_id    INTEGER NOT NULL REFERENCES topics (id) ON DELETE CASCADE,
    user_id     INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    can_read    INTEGER NOT NULL,
    can_publish INTEGER NOT NULL,
    PRIMARY KEY (topic_id, user_id)
);

CREATE INDEX topic_access_user ON topic_access (user_id);

-- Who created the topic by publishing to it. Deleting that user keeps the
-- topic and its messages, so this one is SET NULL rather than CASCADE.
ALTER TABLE topics ADD COLUMN created_by INTEGER REFERENCES users (id) ON DELETE SET NULL;
