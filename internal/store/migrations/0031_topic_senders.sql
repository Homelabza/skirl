-- SPDX-License-Identifier: AGPL-3.0-only
-- SEC3, A3: which senders send to each topic, so a sender's Help page can
-- open that topic's filled-in setup ("Open your setup") and a topic's Send
-- to this topic tab can say what to repeat after an upgrade. A sender is
-- known by the template it posts with (?template=, by its canonical name):
-- Skirl's webhook senders and its Wazuh and Docker integrations all name
-- theirs. Senders that speak plain ntfy (curl, scripts, Apprise, Uptime
-- Kuma, Home Assistant) name none, so they are not recorded.
--
-- files is the Skirl release the sender's own files say they are from:
-- the Wazuh integration's User-Agent from 1.0.0-test.13 on; '' when the
-- sender does not say. Written when a templated publish is taken, at most
-- every few minutes for one topic and template (internal/api/senders.go).
-- Nothing from before this migration is known: a topic gets its row with
-- the next message its sender sends. Safe to run again.

CREATE TABLE IF NOT EXISTS topic_senders (
    topic_id INTEGER NOT NULL REFERENCES topics (id) ON DELETE CASCADE,
    template TEXT    NOT NULL,
    files    TEXT    NOT NULL DEFAULT '',
    first_at INTEGER NOT NULL,
    last_at  INTEGER NOT NULL,
    PRIMARY KEY (topic_id, template)
);
