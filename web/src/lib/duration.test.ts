// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from 'vitest'
import CASES from '../api/fixtures/durations.json'
import { approxDuration, formatDuration, GO_STYLE_TIME, parseDuration } from './duration.ts'

// The cases internal/durations' Go tests run too: the app, the API and the
// commands write and read every one alike.

describe('formatDuration', () => {
  it.each(CASES.format)('writes $ms ms as "$text", and reads it back', ({ ms, text }) => {
    expect(formatDuration(ms)).toBe(text)
    expect(parseDuration(text)).toBe(ms)
  })

  it('writes a negative time with a minus', () => {
    expect(formatDuration(-90_000)).toBe('-1 minute 30 seconds')
  })
})

describe('approxDuration', () => {
  it.each(CASES.approx)('writes $ms ms as "$text"', ({ ms, text }) => {
    expect(approxDuration(ms)).toBe(text)
  })
})

describe('parseDuration', () => {
  it.each(CASES.parse)('reads "$text" as $ms ms', ({ text, ms }) => {
    expect(parseDuration(text)).toBe(ms)
  })

  it.each(CASES.invalid)('refuses "%s"', (text) => {
    expect(parseDuration(text)).toBeNull()
  })

  it('tells Go’s forms from what people write', () => {
    for (const { text } of [...CASES.format, ...CASES.approx]) expect(text).not.toMatch(GO_STYLE_TIME)
    for (const go of ['1m0s', '10m0s', '1h0m0s', '500ms', '5s', '1.5s', '1h30m', '300µs', '10m', '30d', 'every 5s.']) expect(go).toMatch(GO_STYLE_TIME)
    for (const prose of ['1st', 'IPv6 /64', 'SHA256', 'port 25', '2026-12-01T08:00:00Z', 'tk_3f9a', 'nginx:1.30-alpine', '16 MiB']) expect(prose).not.toMatch(GO_STYLE_TIME)
  })

  it('reads what it writes, whatever the value', () => {
    for (let ms = 1; ms < 1e13; ms = Math.ceil(ms * 1.7) + 0.25) {
      expect(parseDuration(formatDuration(ms)), formatDuration(ms)).toBeCloseTo(ms, 6)
      expect(parseDuration(approxDuration(ms)), approxDuration(ms)).not.toBeNull()
    }
  })
})
