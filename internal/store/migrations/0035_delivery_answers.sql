-- SPDX-License-Identifier: AGPL-3.0-only
-- T6 (1.0.0-test.14): what the push service said when it refused a push
-- ("invalid urgency header defined…", {"reason":"BadJwtToken"}), cleaned
-- and cut short (push.AnswerText), so the delivery log can show why and
-- not only "push service refused: 400". A table of its own, as SQLite has
-- no ADD COLUMN IF NOT EXISTS; it goes with its delivery. Safe to run again.
CREATE TABLE IF NOT EXISTS delivery_answers (
    delivery_id INTEGER PRIMARY KEY REFERENCES deliveries (id) ON DELETE CASCADE,
    answer      TEXT    NOT NULL
);
