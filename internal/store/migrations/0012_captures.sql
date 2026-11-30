-- SPDX-License-Identifier: AGPL-3.0-only
-- T1b, section 2: "Listen for a real message". While a topic's capture is
-- on (until listen_until), the webhook bodies sent to it are kept: at most
-- five, at most 64 KB each, the body and its content type and nothing else
-- (no headers, no address). They go when a template is saved from them,
-- when the topic's manager forgets them, or 24 hours after they arrived;
-- with capture off nothing is written here.

CREATE TABLE topic_captures (
    topic_id     INTEGER PRIMARY KEY REFERENCES topics (id) ON DELETE CASCADE,
    listen_until INTEGER NOT NULL,
    started_by   INTEGER REFERENCES users (id) ON DELETE SET NULL
);

CREATE TABLE captured_bodies (
    id           INTEGER PRIMARY KEY,
    topic_id     INTEGER NOT NULL REFERENCES topics (id) ON DELETE CASCADE,
    received_at  INTEGER NOT NULL,
    content_type TEXT    NOT NULL DEFAULT '',
    body         BLOB    NOT NULL
);

CREATE INDEX captured_bodies_topic ON captured_bodies (topic_id, id);
