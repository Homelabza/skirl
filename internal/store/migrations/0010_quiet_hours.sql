-- SPDX-License-Identifier: AGPL-3.0-only
-- M6b, section 7: a user's quiet hours. From start to end (minutes of the
-- day, local to timezone, an IANA name), beginning on the days in days (a
-- bit per weekday, Sunday = 1); during them a message below min_priority
-- is not pushed. No row: off.

CREATE TABLE quiet_hours (
    user_id      INTEGER PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    enabled      INTEGER NOT NULL,
    start_minute INTEGER NOT NULL,
    end_minute   INTEGER NOT NULL,
    days         INTEGER NOT NULL,
    timezone     TEXT    NOT NULL,
    min_priority INTEGER NOT NULL,
    updated_at   INTEGER NOT NULL
);
