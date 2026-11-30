-- SPDX-License-Identifier: AGPL-3.0-only
-- SEC3, AUTH7: where a token was made. A password change asks whether to
-- revoke the tokens made before it, and lists them with whether a browser
-- session made them: a session alone, taken for a moment, could make a
-- token that outlives it.
--
-- A table of its own rather than a column (as 0017 explains: SQLite has no
-- ADD COLUMN IF NOT EXISTS, and the newest migration must be safe to run
-- again). made_by: 'session' (the web app, signed in), 'password' (a user
-- name and password, as ntfy's account API takes them) or 'command' (the
-- skirl command on the server). A token without a row was made before
-- 1.0.0-test.13: where is not known. A rotated token's row says who
-- rotated it. The row goes with its token.
CREATE TABLE IF NOT EXISTS token_origins (
    token_id INTEGER PRIMARY KEY REFERENCES tokens (id) ON DELETE CASCADE,
    made_by  TEXT    NOT NULL CHECK (made_by IN ('session', 'password', 'command'))
);
