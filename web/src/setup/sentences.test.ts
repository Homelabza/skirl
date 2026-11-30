// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from 'vitest'
import { deliverySentence, shortDevice } from './sentences.ts'

describe('recent deliveries as sentences', () => {
  it('names devices shortly', () => {
    expect(shortDevice('Skirl app on iPhone', 'iOS')).toBe('iPhone')
    expect(shortDevice('Firefox on Windows', 'Windows')).toBe('Firefox')
    expect(shortDevice('Kitchen tablet', 'Android')).toBe('Kitchen tablet')
  })
  it('says how many were reached and what happened to the rest', () => {
    expect(
      deliverySentence({
        id: 'x',
        topic: 'alerts-uptime',
        time: 0,
        total: 4,
        counts: { received: 2, skipped: 1, sent: 1 },
        not_received: [
          { user: 'sam', device: 'Skirl app on iPhone', platform: 'iOS', status: 'skipped', reason: 'muted' },
          { user: 'priya', device: 'Firefox on Windows', platform: 'Windows', status: 'sent', reason: '' },
        ],
      }),
    ).toBe("Reached 2 of 4 devices. sam's iPhone skipped (muted), priya's Firefox waiting.")
    expect(deliverySentence({ id: 'y', topic: 'nas', time: 0, total: 1, counts: { received: 1 }, not_received: [] })).toBe('Reached 1 of 1 device.')
  })
})
