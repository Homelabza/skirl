-- SPDX-License-Identifier: AGPL-3.0-only
-- M6c, section 3: custom message templates. A template named like a
-- built-in replaces it until deleted. Each part is a template; NULL is a
-- part not set. actions and events are JSON lists. events, event and
-- reply are Skirl's (the kinds of event a template knows, the one it saw,
-- and what the sender gets back).

CREATE TABLE templates (
    workspace_id INTEGER NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    name         TEXT    NOT NULL,
    title        TEXT,
    message      TEXT,
    priority     TEXT,
    tags         TEXT,
    click        TEXT,
    sequence_id  TEXT,
    actions      TEXT    NOT NULL DEFAULT '[]',
    events       TEXT    NOT NULL DEFAULT '[]',
    event        TEXT,
    reply        TEXT    NOT NULL DEFAULT '',
    updated_at   INTEGER NOT NULL,
    updated_by   INTEGER REFERENCES users (id) ON DELETE SET NULL,
    PRIMARY KEY (workspace_id, name)
);
