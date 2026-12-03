// SPDX-License-Identifier: AGPL-3.0-only

import type { ConsoleSettings } from '../api/types.ts'
import { DAY_MS, formatDuration, HOUR_MS, MINUTE_MS } from '../lib/duration.ts'
import { VISIBILITY } from '../lib/topics.ts'
import { lockText } from '../session/labels.ts'

// Admin → Settings as a list of sections, each its own page
// (docs/specs/T1a-ui.md, section 1): the title, one line saying what the
// section holds, and a short summary of what it is set to now.

export type SettingsSection = { id: string; title: string; what: string; now: (s: ConsoleSettings) => string }

const MB = 1024 * 1024

/** 15, 0.5, 2.25: what was typed, without float noise. */
const num = (n: number) => String(Math.round(n * 100) / 100)

export const SETTINGS_SECTIONS: SettingsSection[] = [
  {
    id: 'topics-and-people',
    title: 'New topics and people',
    what: 'How long new topics keep messages, who may read them signed out, whether they group repeats, and whether new people may create topics.',
    now: (s) =>
      [
        `Keep ${formatDuration(s.defaults.retention_days * DAY_MS)}`,
        VISIBILITY[s.defaults.visibility],
        // RC7, where the server has it.
        s.defaults.grouping && (s.defaults.grouping.repeats ? `repeats grouped, quiet time ${formatDuration(s.defaults.grouping.quiet_minutes * MINUTE_MS)}` : 'repeats not grouped'),
        s.defaults.can_create_topics ? 'people may create topics' : 'people may not create topics',
      ]
        .filter(Boolean)
        .join(' · '),
  },
  {
    id: 'attachments',
    title: 'Attachments',
    what: 'How large the files sent with messages may be, and how long they are kept.',
    now: (s) =>
      [
        `${num(s.messages.file_size_limit / MB)} MB a file`,
        `${num(s.messages.total_size_limit / MB / 1024)} GB in all`,
        `kept ${formatDuration(s.messages.attachment_expiry_hours * HOUR_MS)}`,
      ].join(' · '),
  },
  {
    id: 'scheduled',
    title: 'Scheduled delivery',
    what: 'How far ahead a message may be sent for later.',
    now: (s) => formatDuration(s.messages.max_delay_hours * HOUR_MS),
  },
  {
    id: 'pictures',
    title: 'Pictures from other sites',
    what: 'Whether readers’ browsers load the icons and pictures a publisher links to.',
    now: (s) => (s.messages.load_external_images ? 'On' : 'Off'),
  },
  {
    id: 'sign-in',
    title: 'Sign-in',
    what: 'How long a browser tab may go unused before Skirl asks for the password again. The installed app never locks.',
    now: (s) => (s.sign_in.lock_after ? `Lock after ${lockText(s.sign_in.lock_after)}` : 'Never locks'),
  },
  {
    id: 'https',
    title: 'HTTPS only',
    what: 'Whether browsers are told to open Skirl at its name only over HTTPS (HSTS).',
    now: (s) => (s.https.on ? `On for ${s.https.host}` : 'Off'),
  },
  {
    id: 'rate-limits',
    title: 'Rate limits',
    what: 'How many requests, subscriptions, new topics and failed sign-ins each sender is allowed.',
    now: (s) => (s.rate_limits.locked ? `Off (${s.rate_limits.by || 'set when Skirl was started'})` : 'On'),
  },
]
