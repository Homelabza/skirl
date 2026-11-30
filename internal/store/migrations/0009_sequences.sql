-- SPDX-License-Identifier: AGPL-3.0-only
-- M6b, section 3: update, clear and delete by sequence id. A clear or a
-- delete is stored as an event row of its own (message_clear,
-- message_delete), as ntfy stores it, so ntfy clients that poll or replay
-- see it. Skirl's own readers see messages only, one per sequence: the
-- newest.

ALTER TABLE messages ADD COLUMN event TEXT NOT NULL DEFAULT 'message';

CREATE INDEX messages_sequence ON messages (topic_id, sequence_id, seq);
