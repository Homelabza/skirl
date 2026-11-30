// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from 'vitest'
import type { ConsoleSettings } from '../api/types.ts'
import { SETTINGS_SECTIONS } from './settingsSections.ts'

const MB = 1024 * 1024

const settings: ConsoleSettings = {
  defaults: { retention_days: 30, visibility: 'private', can_create_topics: true },
  rate_limits: { locked: false, values: {} },
  messages: {
    file_size_limit: 15 * MB,
    total_size_limit: 5 * 1024 * MB,
    visitor_size_limit: 100 * MB,
    visitor_daily_download: 500 * MB,
    attachment_expiry_hours: 168,
    max_delay_hours: 72,
    load_external_images: false,
  },
  sign_in: { lock_after: 0, lock_choices: [900, 3600, 28800, 86400, 604800], browser_lifetime: 2592000, shared_lock_after: 900, shared_lifetime: 28800, shared_away: 900 },
  https: { on: false, host: '', max_age: 31536000, here: 'notify.example.com' },
}

const now = (id: string, s = settings) => SETTINGS_SECTIONS.find((x) => x.id === id)?.now(s)

describe('the settings list says what each section is set to', () => {
  it('reads as docs/specs/T1a-ui.md shows it', () => {
    expect(now('topics-and-people')).toBe('Keep 30 days · Private · people may create topics')
    // Times as people write them, with the shared formatter (lib/duration.ts).
    expect(now('attachments')).toBe('15 MB a file · 5 GB in all · kept 7 days')
    expect(now('scheduled')).toBe('3 days')
    expect(now('scheduled', { ...settings, messages: { ...settings.messages, max_delay_hours: 36 } })).toBe('1 day 12 hours')
    expect(now('pictures')).toBe('Off')
    expect(now('rate-limits')).toBe('On')
    expect(now('sign-in')).toBe('Never locks')
    expect(now('sign-in', { ...settings, sign_in: { ...settings.sign_in, lock_after: 3600 } })).toBe('Lock after 1 hour')
    expect(now('https')).toBe('Off')
    expect(now('https', { ...settings, https: { ...settings.https, on: true, host: 'notify.example.com' } })).toBe('On for notify.example.com')
  })

  it('says where rate limits were turned off, and counts in the singular', () => {
    expect(now('rate-limits', { ...settings, rate_limits: { locked: true, by: '--no-rate-limit', values: {} } })).toBe('Off (--no-rate-limit)')
    expect(now('rate-limits', { ...settings, rate_limits: { locked: true, values: {} } })).toBe('Off (set when Skirl was started)')
    const one = { ...settings, defaults: { retention_days: 1, visibility: 'public_read' as const, can_create_topics: false } }
    expect(now('topics-and-people', one)).toBe('Keep 1 day · Anyone can read · people may not create topics')
    expect(now('scheduled', { ...settings, messages: { ...settings.messages, max_delay_hours: 1 } })).toBe('1 hour')
    expect(now('attachments', { ...settings, messages: { ...settings.messages, file_size_limit: 0.5 * MB } })).toMatch(/^0\.5 MB a file/)
  })

  it('has one page per section, each with its own address', () => {
    expect(SETTINGS_SECTIONS.map((s) => s.id)).toEqual(['topics-and-people', 'attachments', 'scheduled', 'pictures', 'sign-in', 'https', 'rate-limits'])
  })
})
