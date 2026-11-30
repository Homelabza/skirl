-- SPDX-License-Identifier: AGPL-3.0-only
-- M6b, section 2: scheduled delivery. A scheduled message is stored at once
-- with scheduled = 1 and its time the time it comes due. Every reader
-- leaves it out until then (polls only with scheduled=1, as in ntfy). When
-- it comes due it is stored again with a new seq, so read state and
-- replays see it as arriving then.

ALTER TABLE messages ADD COLUMN scheduled INTEGER NOT NULL DEFAULT 0;

CREATE INDEX messages_due ON messages (time) WHERE scheduled = 1;
