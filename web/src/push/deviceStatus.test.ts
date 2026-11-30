// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from 'vitest'
import { deviceStatus, eventText } from './deviceStatus.ts'

const now = new Date('2026-11-29T12:00:00Z')
const at = (secondsAgo: number) => Math.floor(now.getTime() / 1000) - secondsAgo

describe('a device status (SEC3 A2)', () => {
  it('says what is known and how old it is', () => {
    expect(deviceStatus({ state: 'receiving', last_received_at: at(120) }, now)).toEqual({
      label: 'Receiving, last confirmed 2 min ago',
      icon: 'ok',
      test: false,
    })
  })
  it('never says waiting for a device that confirmed once', () => {
    // A legacy row the server reads as receiving, and one asleep since.
    expect(deviceStatus({ state: 'receiving', last_received_at: at(86400) }, now).label).toMatch(/^Receiving, last confirmed/)
  })
  it('asks for a test only for one of the three reasons, in those words', () => {
    const failed = deviceStatus({ state: 'receiving', last_received_at: at(60), attention: 'failed', failed_reason: 'push service refused: 403' }, now)
    expect(failed).toMatchObject({ icon: 'warning', test: true, reason: 'A notification failed to reach it since it last confirmed one (push service refused: 403)' })
    expect(deviceStatus({ state: 'receiving', last_received_at: at(60), attention: 'build' }, now).reason).toBe(
      "Skirl's code on it changed since it last confirmed a notification",
    )
    expect(deviceStatus({ state: 'receiving', last_received_at: at(31 * 86400), attention: 'stale' }, now).reason).toBe('Nothing confirmed for 30 days')
  })
  it('waits for a first notification, and is not receiving once dropped', () => {
    expect(deviceStatus({ state: 'waiting' }, now)).toMatchObject({ label: 'Waiting for its first notification', test: true })
    expect(deviceStatus({ state: 'failing', last_received_at: at(60) }, now)).toMatchObject({ label: 'Not receiving', icon: 'failed', test: false })
  })
  it('words its history', () => {
    expect(eventText({ at: 1, kind: 'returned' })).toBe('Signed in again on it: the same device')
    expect(eventText({ at: 1, kind: 'confirmed', detail: 'b1' })).toBe('Confirmed a notification (Skirl b1)')
    expect(eventText({ at: 1, kind: 'new_subscription', detail: 'new push key' })).toBe('Moved to the new push key')
  })
})
