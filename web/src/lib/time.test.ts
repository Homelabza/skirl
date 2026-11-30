// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from 'vitest'
import { dayGroup, daysAgo, formatTime } from './time.ts'

const now = new Date(2026, 10, 25, 15, 30) // Wednesday 25 November 2026, 15:30 local
const at = (...a: [number, number, number, number?, number?]) => new Date(a[0], a[1], a[2], a[3] ?? 0, a[4] ?? 0).getTime() / 1000

describe('formatTime', () => {
  it('shows the clock time today', () => {
    expect(formatTime(at(2026, 10, 25, 9, 5), now, 'en-GB').label).toBe('09:05')
    expect(formatTime(at(2026, 10, 25, 0, 0), now, 'en-GB').label).toBe('00:00')
    // 24-hour clock even where the locale prefers 12 hours.
    expect(formatTime(at(2026, 10, 25, 21, 52), now, 'en-US').label).toBe('21:52')
  })

  it('shows the weekday for the six days before', () => {
    expect(formatTime(at(2026, 10, 24, 23, 10), now, 'en-GB').label).toBe('Tue')
    expect(formatTime(at(2026, 10, 19, 8), now, 'en-GB').label).toBe('Thu')
  })

  it('shows the date from a week back, month and year in other years', () => {
    expect(formatTime(at(2026, 10, 18, 8), now, 'en-GB').label).toBe('18 Nov')
    // ICU versions differ on the apostrophe ("Dec ’25" or "Dec 25").
    expect(formatTime(at(2025, 11, 31, 8), now, 'en-GB').label).toMatch(/^Dec \u2019?25$/)
  })

  it('gives the full timestamp and ISO time', () => {
    const t = formatTime(at(2026, 10, 25, 9, 5), now, 'en-GB')
    expect(t.full).toContain('25 November 2026')
    expect(t.full).toContain('09:05:00')
    expect(t.iso).toBe(new Date(2026, 10, 25, 9, 5).toISOString())
    // The 24-hour clock of the label, beside it (RC1: "5:52:10 PM" beside "17:52").
    expect(formatTime(at(2026, 10, 25, 21, 52), now, 'en-US').full).toContain('21:52:00')
  })

  it('counts calendar days, not 24-hour spans', () => {
    expect(daysAgo(new Date(2026, 10, 24, 23, 59), new Date(2026, 10, 25, 0, 1))).toBe(1)
    expect(daysAgo(new Date(2026, 2, 28, 12), new Date(2026, 2, 30, 12))).toBe(2) // across a DST change in Europe
  })
})

describe('dayGroup', () => {
  it('names today, yesterday, the week and older dates', () => {
    expect(dayGroup(at(2026, 10, 25, 1), now, 'en-GB').label).toBe('Today')
    expect(dayGroup(at(2026, 10, 24, 23), now, 'en-GB').label).toBe('Yesterday')
    expect(dayGroup(at(2026, 10, 21, 12), now, 'en-GB').label).toBe('Saturday')
    expect(dayGroup(at(2026, 10, 10, 12), now, 'en-GB').label).toBe('10 November')
    expect(dayGroup(at(2025, 10, 10, 12), now, 'en-GB').label).toBe('10 November 2025')
  })

  it('keys by calendar day', () => {
    expect(dayGroup(at(2026, 10, 24, 1), now).key).toBe(dayGroup(at(2026, 10, 24, 23), now).key)
    expect(dayGroup(at(2026, 10, 24, 23), now).key).not.toBe(dayGroup(at(2026, 10, 25, 0), now).key)
  })
})
