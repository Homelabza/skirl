// SPDX-License-Identifier: AGPL-3.0-only

// "Check this device" (docs/specs/T5.md, section 3): each step a
// notification takes on this device, one line each, that passes, fails
// with what to do, or is still waiting, with a time limit. Pure: the lines
// follow from what the run found (push/selfTestRun.ts) and the clock. The
// admin's "Send a test" shows the last three (testLines).

import type { Delivery, Device } from '../api/types.ts'
import { handlerText } from './handler.ts'
import type { Permission } from './state.ts'

export type StepId = 'permission' | 'subscription' | 'worker' | 'test' | 'arrived' | 'handler'
/** warn: not a failure of the check, but something to do (an older Skirl code on the device). */
export type LineStatus = 'pass' | 'fail' | 'warn' | 'wait' | 'skipped'
/** found: what was found; fix: what to do, for a line that fails; later: not reached yet. */
export type Line = { id: StepId; status: LineStatus; title: string; found: string; fix?: string; later?: true }

/** How long the worker has to say its build: one that does not is from before workers said it (docs/specs/T5.md). */
export const ASK_MS = 3_000
/** How long a test has to be confirmed by the device. */
export const ARRIVE_MS = 60_000
/** How long after the receipt an error report may still come. */
export const HANDLER_MS = 5_000

export type PermissionFact = { state: Permission | 'unsupported'; unblock: string }
export type SubscriptionFact =
  | { state: 'checking' }
  | { state: 'ok'; device: Device }
  /** none: no subscription; other-key: made with another key than the server's;
   * unknown: the server has no device for it; gone: the push service dropped it. */
  | { state: 'none' | 'other-key' | 'unknown' | 'gone' }
  | { state: 'error'; text: string }
/** expected: the server's build, "" when it did not say. from: the build before an update (null: it did not say). */
export type WorkerFact =
  | { state: 'asking' }
  | { state: 'none' }
  | { state: 'updating'; from: string | null; to: string }
  | { state: 'ok'; build: string; expected: string; updated?: { from: string | null } }
  | { state: 'old'; build: string | null; expected: string }
/** at: when it was sent (ms, this device's clock). */
export type TestFact = { state: 'sending'; at: number } | { state: 'error'; at: number; text: string } | { state: 'sent'; at: number; delivery: Delivery }

/** done: the run is past its own steps; what is left follows the test. */
export type Facts = { done: boolean; permission?: PermissionFact; subscription?: SubscriptionFact; worker?: WorkerFact; test?: TestFact }

export const TITLES: Record<StepId, string> = {
  permission: 'Notifications allowed',
  subscription: 'Push subscription',
  worker: "Skirl's code on this device",
  test: 'Test notification sent',
  arrived: 'Test notification arrived',
  handler: 'Handled without an error',
}

const line = (id: StepId, status: LineStatus, found: string, fix?: string): Line => ({ id, status, title: TITLES[id], found, ...(fix ? { fix } : {}) })
const notYet = (id: StepId): Line => ({ ...line(id, 'wait', 'Not checked yet.'), later: true })

const REOPEN = 'Close Skirl completely and open it again (on an iPhone or iPad, swipe it away in the app switcher), then check again.'

function permissionLine(f: Facts): Line {
  const p = f.permission
  if (!p) return notYet('permission')
  switch (p.state) {
    case 'granted':
      return line('permission', 'pass', 'Notifications are allowed for Skirl here.')
    case 'denied':
      return line('permission', 'fail', 'Notifications are blocked for this site.', p.unblock)
    case 'default':
      return line('permission', 'fail', 'Notifications are not allowed yet.', 'Press Allow notifications above, and allow them when the browser asks.')
    case 'unsupported':
      return line(
        'permission',
        'fail',
        'This browser cannot receive notifications.',
        'Open Skirl in Chrome, Edge, Firefox or Safari. On an iPhone or iPad, open it from the Home Screen.',
      )
  }
}

function subscriptionLine(f: Facts): Line {
  const s = f.subscription
  if (!s) return f.done ? line('subscription', 'skipped', 'Not checked: notifications are not allowed.') : notYet('subscription')
  switch (s.state) {
    case 'checking':
      return line('subscription', 'wait', 'Checking…')
    case 'ok':
      return line('subscription', 'pass', "Subscribed with this server's key, and the server knows this device.")
    case 'none':
      return line('subscription', 'fail', 'This browser has no push subscription.', 'Press Turn on notifications above.')
    case 'other-key':
      return line('subscription', 'fail', "The subscription was made with another key than this server's.", 'Press Turn off, then Turn on notifications.')
    case 'unknown':
      return line('subscription', 'fail', 'The server does not know this subscription.', 'Press Turn on notifications above to register this device again.')
    case 'gone':
      return line(
        'subscription',
        'fail',
        'The push service no longer takes notifications for this subscription.',
        'Press Turn on notifications above to get a new one.',
      )
    case 'error':
      return line('subscription', 'fail', `It could not be checked: ${s.text}`)
  }
}

function workerLine(f: Facts): Line {
  const w = f.worker
  if (!w) return notYet('worker')
  switch (w.state) {
    case 'asking':
      return line('worker', 'wait', 'Asking it which version it is…')
    case 'updating':
      return line('worker', 'wait', w.to ? `Updating it to the server's version, build ${w.to}…` : "Updating it to the server's version…")
    case 'none':
      return line('worker', 'fail', 'It is not installed in this browser.', 'Reload this page. If that does not help, close every Skirl window and tab and open Skirl again.')
    case 'ok':
      if (w.updated) {
        return line('worker', 'pass', w.updated.from ? `Updated just now from build ${w.updated.from} to build ${w.build}, the server's.` : `Updated just now to build ${w.build}, the server's.`)
      }
      if (!w.expected) return line('worker', 'pass', `Installed, build ${w.build}. The server did not say which build it runs, so they were not compared.`)
      return line('worker', 'pass', `Up to date (build ${w.build}).`)
    case 'old':
      // An older worker is what "Needs to open Skirl once to update" means, not a failure of the check.
      return line(
        'worker',
        'warn',
        w.build ? `Older: build ${w.build}, and the server runs build ${w.expected}. Open Skirl once to update it.` : 'Older: it does not say its build. Open Skirl once to update it.',
        `If this stays, ${REOPEN[0].toLowerCase()}${REOPEN.slice(1)}`,
      )
  }
}

/** Whether a step before the test failed, so no test was sent. */
function blocked(f: Facts): boolean {
  return f.done && !f.test
}

/**
 * How the test's lines name the device: "this device" on the device itself
 * (Check this device), "the device" in the admin's Send a test, which goes
 * to anyone's device and is read on the admin's own (RC1, item 7).
 */
export type DeviceWords = { The: string; the: string }
export const THIS_DEVICE: DeviceWords = { The: 'This device', the: 'this device' }
export const THE_DEVICE: DeviceWords = { The: 'The device', the: 'the device' }

/**
 * The test's three lines: sent, arrived (confirmed by the device), and
 * handled without an error. notSent: why there is no test, when nothing
 * was sent because a step before failed. dev: how the device is named.
 */
export function testLines(t: TestFact | undefined, now: number, notSent?: string, dev: DeviceWords = THIS_DEVICE): [Line, Line, Line] {
  if (!t) {
    if (notSent) {
      return [line('test', 'skipped', notSent), line('arrived', 'skipped', 'Not checked: no test was sent.'), line('handler', 'skipped', 'Not checked: no test was sent.')]
    }
    return [notYet('test'), notYet('arrived'), notYet('handler')]
  }
  const noTest = (): [Line, Line] => [line('arrived', 'skipped', 'Not checked: the test was not sent.'), line('handler', 'skipped', 'Not checked: the test was not sent.')]
  if (t.state === 'sending') return [line('test', 'wait', 'Sending…'), notYet('arrived'), notYet('handler')]
  if (t.state === 'error') return [line('test', 'fail', t.text), ...noTest()]
  const d = t.delivery
  const late = now - t.at >= ARRIVE_MS
  switch (d.status) {
    case 'skipped':
      return [line('test', 'fail', `Not sent: ${d.reason ?? 'no reason given'}.`), ...noTest()]
    case 'failed':
      return [line('test', 'fail', `The push service refused it (${d.reason ?? 'no reason given'}).`, 'Press Turn off, then Turn on notifications, and check again.'), ...noTest()]
    case 'queued':
      if (late) return [line('test', 'fail', `The push service did not take it within ${ARRIVE_MS / 1000} seconds.`, 'Check again in a few minutes.'), ...noTest()]
      return [line('test', 'wait', d.attempts > 0 ? `The push service is busy; Skirl is trying again (attempt ${d.attempts + 1})…` : 'Sending…'), notYet('arrived'), notYet('handler')]
    case 'sent':
    case 'received':
      return [line('test', 'pass', 'The push service took it.'), arrivedLine(t, d, now, dev), handlerLine(t, d, now, dev)]
  }
}

/**
 * When the receipt came, on this device's clock: the server's times of
 * the row, from when it was sent (at; the server made the row at that
 * moment), so the clocks need not agree.
 */
function receivedAt(t: { at: number }, d: Delivery): number {
  return t.at + Math.max(0, (d.received_at ?? 0) - d.created_at) * 1000
}

function arrivedLine(t: TestFact & { state: 'sent' }, d: Delivery, now: number, dev: DeviceWords): Line {
  if (d.status === 'received') {
    const n = Math.max(0, (d.received_at ?? 0) - (d.sent_at || d.created_at))
    return line('arrived', 'pass', `${dev.The} confirmed it ${n <= 1 ? 'within a second' : `after ${n} seconds`}.`)
  }
  const waited = Math.max(0, Math.floor((now - t.at) / 1000))
  if (now - t.at < ARRIVE_MS) return line('arrived', 'wait', `Waiting for ${dev.the} to confirm it (${waited} of ${ARRIVE_MS / 1000} seconds)…`)
  return line(
    'arrived',
    'fail',
    `${dev.The} did not confirm it within ${ARRIVE_MS / 1000} seconds.`,
    "If the test notification showed, Skirl's code here could not report back: close Skirl completely, open it again and check again. If nothing showed, allow notifications for Skirl (or for this browser) in the device's settings.",
  )
}

function handlerLine(t: TestFact & { state: 'sent' }, d: Delivery, now: number, dev: DeviceWords): Line {
  if (d.handler) return line('handler', 'fail', `${handlerText(d.handler)}.`, `${REOPEN} If it fails the same way, the step and the error say where.`)
  if (d.status !== 'received') {
    if (now - t.at < ARRIVE_MS) return notYet('handler')
    return line('handler', 'skipped', `Not checked: nothing came back from ${dev.the}.`)
  }
  if (now - receivedAt(t, d) < HANDLER_MS) return line('handler', 'wait', 'Waiting a few seconds for an error report…')
  return line('handler', 'pass', `Skirl's code on ${dev.the} reported no error.`)
}

/** The six lines of "Check this device". */
export function lines(f: Facts, now: number): Line[] {
  return [permissionLine(f), subscriptionLine(f), workerLine(f), ...testLines(f.test, now, blocked(f) ? 'Not sent: the steps above must pass first.' : undefined)]
}

/** Whether every line has its answer: nothing is waiting any more. */
export function settled(ls: Line[]): boolean {
  return ls.every((l) => l.status !== 'wait')
}

/** Whether a test's lines have their answers, so it need not be fetched again. */
export function testSettled(t: TestFact, now: number): boolean {
  return settled(testLines(t, now))
}

/** The test's delivery as the page last saw it: what followed the answer to sending it, once there is one. */
export function latest(sent: Delivery, followed: Delivery | undefined): Delivery {
  return followed && followed.id === sent.id ? followed : sent
}
