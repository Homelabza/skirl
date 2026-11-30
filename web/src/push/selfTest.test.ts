// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from 'vitest'
import F from '../api/fixtures/contract4.json'
import type { Delivery, Device } from '../api/types.ts'
import { ARRIVE_MS, type Facts, HANDLER_MS, lines, settled, type TestFact, testLines } from './selfTest.ts'

// docs/specs/T5.md, section 3: "Check this device", one line per step,
// each passing, failing with what to do, or still waiting, with a time
// limit. The lines follow from the facts and the clock alone.

const device = F.deviceCurrent as Device
const sent = F.deliverySent as Delivery
const received = F.deliveryReceived as Delivery
const T0 = 1_000_000

const ok: Facts = {
  done: true,
  permission: { state: 'granted', unblock: '' },
  subscription: { state: 'ok', device },
  worker: { state: 'ok', build: 'mhx2k9q1', expected: 'mhx2k9q1' },
}
const at = (f: Facts, now: number, id: string) => lines(f, now).find((l) => l.id === id)
const sentTest = (d: Delivery): TestFact => ({ state: 'sent', at: T0, delivery: d })

describe('Check this device: the lines', () => {
  it('has six lines, in the order a notification takes', () => {
    expect(lines({ done: false }, T0).map((l) => l.id)).toEqual(['permission', 'subscription', 'worker', 'test', 'arrived', 'handler'])
    // Before anything is known, every line waits.
    expect(lines({ done: false }, T0).every((l) => l.status === 'wait')).toBe(true)
  })

  it('all green: permission, subscription, worker, sent, arrived, no error', () => {
    const f = { ...ok, test: sentTest(received) }
    const ls = lines(f, T0 + 1000 + HANDLER_MS)
    expect(ls.map((l) => l.status)).toEqual(['pass', 'pass', 'pass', 'pass', 'pass', 'pass'])
    expect(ls.map((l) => l.found)).toEqual([
      'Notifications are allowed for Skirl here.',
      "Subscribed with this server's key, and the server knows this device.",
      'Up to date (build mhx2k9q1).',
      'The push service took it.',
      'This device confirmed it within a second.',
      "Skirl's code on this device reported no error.",
    ])
    expect(settled(ls)).toBe(true)
  })

  describe('permission', () => {
    it('fails when blocked, with the steps to allow it again', () => {
      const l = at({ done: true, permission: { state: 'denied', unblock: 'Open the Settings app, then Notifications.' } }, T0, 'permission')
      expect(l).toMatchObject({ status: 'fail', found: 'Notifications are blocked for this site.', fix: 'Open the Settings app, then Notifications.' })
    })

    it('fails when not asked yet, and when the browser has no push', () => {
      expect(at({ done: true, permission: { state: 'default', unblock: '' } }, T0, 'permission')).toMatchObject({ status: 'fail', fix: expect.stringMatching(/^Press Allow notifications/) })
      expect(at({ done: true, permission: { state: 'unsupported', unblock: '' } }, T0, 'permission')).toMatchObject({ status: 'fail', found: 'This browser cannot receive notifications.' })
    })

    it('skips the subscription and the test once it failed', () => {
      const ls = lines({ done: true, permission: { state: 'denied', unblock: '' }, worker: { state: 'ok', build: 'b', expected: 'b' } }, T0)
      expect(ls.map((l) => l.status)).toEqual(['fail', 'skipped', 'pass', 'skipped', 'skipped', 'skipped'])
      expect(ls[3].found).toBe('Not sent: the steps above must pass first.')
      expect(settled(ls)).toBe(true)
    })
  })

  describe('subscription', () => {
    it('waits while checking', () => {
      expect(at({ done: false, permission: ok.permission, subscription: { state: 'checking' } }, T0, 'subscription')?.status).toBe('wait')
    })

    it('fails, with what to do, for each way it can be wrong', () => {
      for (const [state, found] of [
        ['none', 'This browser has no push subscription.'],
        ['other-key', "The subscription was made with another key than this server's."],
        ['unknown', 'The server does not know this subscription.'],
        ['gone', 'The push service no longer takes notifications for this subscription.'],
      ] as const) {
        const l = at({ ...ok, subscription: { state } }, T0, 'subscription')
        expect(l, state).toMatchObject({ status: 'fail', found })
        expect(l?.fix, state).toMatch(/^Press Turn/)
      }
      expect(at({ ...ok, subscription: { state: 'error', text: 'Something went wrong.' } }, T0, 'subscription')).toMatchObject({ status: 'fail', found: 'It could not be checked: Something went wrong.' })
    })
  })

  describe('worker', () => {
    it('waits while asking and while updating', () => {
      expect(at({ ...ok, worker: { state: 'asking' } }, T0, 'worker')?.status).toBe('wait')
      expect(at({ ...ok, worker: { state: 'updating', from: 'mhw7c3p0', to: 'mhx2k9q1' } }, T0, 'worker')).toMatchObject({
        status: 'wait',
        found: "Updating it to the server's version, build mhx2k9q1…",
      })
    })

    it('passes when updated, and says so', () => {
      expect(at({ ...ok, worker: { state: 'ok', build: 'mhx2k9q1', expected: 'mhx2k9q1', updated: { from: 'mhw7c3p0' } } }, T0, 'worker')?.found).toBe(
        "Updated just now from build mhw7c3p0 to build mhx2k9q1, the server's.",
      )
      expect(at({ ...ok, worker: { state: 'ok', build: 'mhx2k9q1', expected: 'mhx2k9q1', updated: { from: null } } }, T0, 'worker')?.found).toBe(
        "Updated just now to build mhx2k9q1, the server's.",
      )
    })

    it('passes, saying so, when the server did not say its build', () => {
      expect(at({ ...ok, worker: { state: 'ok', build: 'mhx2k9q1', expected: '' } }, T0, 'worker')).toMatchObject({ status: 'pass', found: expect.stringMatching(/not compared\.$/) })
    })

    it('fails when missing', () => {
      expect(at({ ...ok, worker: { state: 'none' } }, T0, 'worker')).toMatchObject({ status: 'fail', fix: expect.stringMatching(/^Reload this page/) })
    })

    it('warns, without failing the check, when it is still older after the update', () => {
      expect(at({ ...ok, worker: { state: 'old', build: 'mhw7c3p0', expected: 'mhx2k9q1' } }, T0, 'worker')).toMatchObject({
        status: 'warn',
        found: 'Older: build mhw7c3p0, and the server runs build mhx2k9q1. Open Skirl once to update it.',
        fix: expect.stringMatching(/^If this stays, close Skirl completely .*swipe it away/),
      })
      // An older one does not answer.
      expect(at({ ...ok, worker: { state: 'old', build: null, expected: 'mhx2k9q1' } }, T0, 'worker')).toMatchObject({
        status: 'warn',
        found: 'Older: it does not say its build. Open Skirl once to update it.',
      })
      // The test is still sent and followed.
      const ls = lines({ ...ok, worker: { state: 'old', build: null, expected: 'mhx2k9q1' }, test: sentTest(received) }, T0 + 1000 + HANDLER_MS)
      expect(ls.map((l) => l.status)).toEqual(['pass', 'pass', 'warn', 'pass', 'pass', 'pass'])
      expect(settled(ls)).toBe(true)
    })
  })

  describe('the test', () => {
    it('waits while sending, and fails with the answer when it could not be sent', () => {
      expect(lines({ ...ok, done: false, test: { state: 'sending', at: T0 } }, T0).slice(3).map((l) => l.status)).toEqual(['wait', 'wait', 'wait'])
      const ls = lines({ ...ok, test: { state: 'error', at: T0, text: 'Too many requests. Try again in 40 seconds.' } }, T0)
      expect(ls.slice(3).map((l) => [l.status, l.found])).toEqual([
        ['fail', 'Too many requests. Try again in 40 seconds.'],
        ['skipped', 'Not checked: the test was not sent.'],
        ['skipped', 'Not checked: the test was not sent.'],
      ])
    })

    it('fails when skipped or refused, with the reason', () => {
      expect(at({ ...ok, test: sentTest({ ...sent, status: 'skipped', reason: 'device failing' }) }, T0, 'test')).toMatchObject({ status: 'fail', found: 'Not sent: device failing.' })
      expect(at({ ...ok, test: sentTest({ ...sent, status: 'failed', reason: 'push service refused: 403' }) }, T0, 'test')).toMatchObject({
        status: 'fail',
        found: 'The push service refused it (push service refused: 403).',
      })
    })

    it('waits while queued, and times out', () => {
      const q = sentTest({ ...sent, status: 'queued', attempts: 1 })
      expect(at({ ...ok, test: q }, T0 + 1000, 'test')).toMatchObject({ status: 'wait', found: 'The push service is busy; Skirl is trying again (attempt 2)…' })
      expect(at({ ...ok, test: q }, T0 + ARRIVE_MS, 'test')?.status).toBe('fail')
    })
  })

  describe('arrived', () => {
    it('waits for the receipt, counting', () => {
      expect(at({ ...ok, test: sentTest(sent) }, T0 + 12_400, 'arrived')).toMatchObject({ status: 'wait', found: 'Waiting for this device to confirm it (12 of 60 seconds)…' })
      expect(at({ ...ok, test: sentTest(sent) }, T0 + 12_400, 'handler')?.status).toBe('wait')
    })

    it('passes once received, saying how long it took', () => {
      expect(at({ ...ok, test: sentTest({ ...received, received_at: received.created_at + 7 }) }, T0, 'arrived')?.found).toBe('This device confirmed it after 7 seconds.')
    })

    it('times out after 60 seconds, with what to do', () => {
      const ls = lines({ ...ok, test: sentTest(sent) }, T0 + ARRIVE_MS)
      expect(ls[4]).toMatchObject({ status: 'fail', found: 'This device did not confirm it within 60 seconds.', fix: expect.stringMatching(/^If the test notification showed/) })
      expect(ls[5]).toMatchObject({ status: 'skipped', found: 'Not checked: nothing came back from this device.' })
      expect(settled(ls)).toBe(true)
    })
  })

  describe('handler', () => {
    it('waits a few seconds after the receipt for an error report, by the server\'s times', () => {
      // Received 1 s after the row was made: the wait ends 1 s + HANDLER_MS after it was sent.
      const f = { ...ok, test: sentTest(received) }
      expect(at(f, T0 + 1000 + HANDLER_MS - 1, 'handler')).toMatchObject({ status: 'wait', found: 'Waiting a few seconds for an error report…' })
      expect(at(f, T0 + 1000 + HANDLER_MS, 'handler')?.status).toBe('pass')
    })

    it('says a notification shown without its buttons or picture', () => {
      const h = (step: string) => ({ ...received, handler: { step, error: 'TypeError', message: 'x', at: 1 } })
      expect(at({ ...ok, test: sentTest(h('actions')) }, T0, 'handler')).toMatchObject({ status: 'fail', found: 'Shown without its buttons: TypeError (x).' })
      expect(at({ ...ok, test: sentTest(h('image')) }, T0, 'handler')?.found).toBe('Shown without its picture: TypeError (x).')
    })

    it('fails with the step and the error, in plain words', () => {
      const l = at({ ...ok, test: sentTest(F.deliveryHandlerFailed as Delivery) }, T0, 'handler')
      expect(l).toMatchObject({
        status: 'fail',
        found: "Shown by the phone, but Skirl's code on the device failed at setting the app badge: TypeError (setAppBadge is not a function).",
      })
      expect(l?.fix).toMatch(/the step and the error say where\.$/)
    })

    it('shows a report that came without a receipt', () => {
      const f = { ...ok, test: sentTest({ ...sent, handler: { step: 'receipt', error: 'TypeError', message: 'Load failed', at: 1 } }) }
      const ls = lines(f, T0 + ARRIVE_MS)
      expect(ls[4].status).toBe('fail')
      expect(ls[5]).toMatchObject({ status: 'fail', found: "Shown by the phone, but Skirl's code on the device failed at confirming it arrived: TypeError (Load failed)." })
    })
  })
})

describe("the admin's Send a test", () => {
  it('is the last three lines, followed the same way', () => {
    expect(testLines(sentTest(sent), T0 + 3000).map((l) => l.status)).toEqual(['pass', 'wait', 'wait'])
    expect(testLines(sentTest(received), T0 + 1000 + HANDLER_MS).map((l) => l.status)).toEqual(['pass', 'pass', 'pass'])
    expect(testLines(sentTest(F.deliveryShowFailed as Delivery), T0)[2].found).toBe(
      "Arrived, but Skirl's code on the device could not show it: TypeError (Failed to execute 'showNotification').",
    )
    expect(testLines(sentTest(sent), T0 + ARRIVE_MS)[1].status).toBe('fail')
  })
})
