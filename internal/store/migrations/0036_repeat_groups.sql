-- SPDX-License-Identifier: AGPL-3.0-only
-- RC7 (1.0.0-rc.7): repeats are one notification with a counter. Messages
-- in the same topic with the same priority and the same subject (the
-- title, or the text when there is none) that keep arriving form a group:
-- the first alerts, the rest join it, and the app and the notification
-- show it once with how many it holds. Every message stays a message of
-- its own: grouping is only how Skirl's own app and notifications show
-- them, and the ntfy routes never see it.
--
-- Tables of their own rather than new columns of messages, topics and
-- deliveries (as 0017 explains: SQLite has no ADD COLUMN IF NOT EXISTS,
-- and the newest migration must be safe to run again). Each row goes with
-- what it is keyed by, so the retention job and every delete take it with
-- their message, topic or delivery as they are. Safe to run again.

-- One row per message in a group, from the first on. key is what makes
-- two messages repeats (store.GroupKey: the topic, the priority as it
-- counts, the subject); group_seq is the seq of the group's first message
-- (its own for the first), and began that message's time, so the group's
-- longest life still counts from it once the first is deleted. A message
-- with no row is in no group: one sent with a sequence id, one sent while
-- its topic did not group, one stored before this migration, a clear or
-- delete event.
CREATE TABLE IF NOT EXISTS message_groups (
    seq       INTEGER PRIMARY KEY REFERENCES messages (seq) ON DELETE CASCADE,
    key       TEXT    NOT NULL,
    group_seq INTEGER NOT NULL,
    began     INTEGER NOT NULL
);

-- Whether a new message joins a group: the newest of its kind.
CREATE INDEX IF NOT EXISTS message_groups_key ON message_groups (key, seq);
-- A group's messages, newest first; and whether a later one replaces a row.
CREATE INDEX IF NOT EXISTS message_groups_group ON message_groups (group_seq, seq);

-- A topic's grouping (its Settings tab). A topic without a row groups,
-- with a quiet time of 15 minutes: every topic made before this migration,
-- and any made while the admin's default for new topics was that.
CREATE TABLE IF NOT EXISTS topic_grouping (
    topic_id      INTEGER PRIMARY KEY REFERENCES topics (id) ON DELETE CASCADE,
    repeats       INTEGER NOT NULL DEFAULT 1 CHECK (repeats IN (0, 1)),
    quiet_minutes INTEGER NOT NULL DEFAULT 15 CHECK (quiet_minutes BETWEEN 5 AND 60)
);

-- A delivery of a grouped message to a device. grouped: a repeat on a
-- device already alerted for its group, so it does not alert again
-- (skipped with push.ReasonGrouped, or pushed quietly as an update of the
-- notification there); 0 for the delivery that alerted the device.
-- closed_at: when the device said the person closed this delivery's
-- notification (swiped it away or tapped it); 0 if not. Later repeats of
-- the group are then not pushed to that device until the group ends.
CREATE TABLE IF NOT EXISTS delivery_groups (
    delivery_id INTEGER PRIMARY KEY REFERENCES deliveries (id) ON DELETE CASCADE,
    grouped     INTEGER NOT NULL DEFAULT 0 CHECK (grouped IN (0, 1)),
    closed_at   INTEGER NOT NULL DEFAULT 0
);
