-- SPDX-License-Identifier: AGPL-3.0-only
-- T4 review: since=<id> of a deleted message. ntfy v2.38.2 keeps a deleted
-- message's row (the delete is an event row of its own), so a client that
-- reconnects with since=<that id> gets what came after it. Skirl removes
-- the message, and the id was then unknown: everything was replayed. This
-- keeps where it was (its id, topic and seq, nothing it said) until it
-- would have expired, as ntfy keeps the row until then.

CREATE TABLE IF NOT EXISTS deleted_messages (
    id       TEXT    PRIMARY KEY,
    topic_id INTEGER NOT NULL REFERENCES topics (id) ON DELETE CASCADE,
    seq      INTEGER NOT NULL,
    expires  INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS deleted_messages_expires ON deleted_messages (expires);
CREATE INDEX IF NOT EXISTS deleted_messages_topic ON deleted_messages (topic_id);
