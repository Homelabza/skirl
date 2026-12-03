// SPDX-License-Identifier: AGPL-3.0-only

// The receipt and the failure beacon (docs/specs/T5.md, sections 1 and 2):
// the worker tells its own server that a push arrived, and which of its
// steps failed and how. Both go to this server only (a relative URL),
// without cookies, authorised by the push's receipt token alone. Neither
// ever carries a message's title, body or topic.

import type { Net } from './env.ts'

/** The steps a beacon names (contract 3 of the T5 brief). */
export type Step = 'receipt' | 'parse' | 'show' | 'actions' | 'image' | 'badge' | 'withdrawn' | 'click'

const NAME = /^[A-Za-z]{1,40}$/
const MAX_MESSAGE = 200
/** Shorter values are not hidden in an error's message: they would hide ordinary words. */
const MIN_HIDDEN = 4

/**
 * An error as a beacon carries it: its name ([A-Za-z], else "Error") and
 * its message on one line, at most 200 characters, with each of hide
 * (the receipt token, the title, the body) taken out wherever it appears.
 * Anything thrown that is not an object gives no message.
 */
export function describeError(err: unknown, hide: readonly string[] = []): { error: string; message: string } {
  let error = 'Error'
  let message = ''
  try {
    if (typeof err === 'object' && err !== null) {
      const e = err as { name?: unknown; message?: unknown }
      if (typeof e.name === 'string' && NAME.test(e.name)) error = e.name
      if (typeof e.message === 'string') message = e.message
    }
  } catch {
    /* a getter that throws: the defaults */
  }
  for (const h of hide) if (h.length >= MIN_HIDDEN) message = message.split(h).join('…')
  message = message.replace(/\s+/g, ' ').trim()
  if (message.length > MAX_MESSAGE) {
    const last = message.charCodeAt(MAX_MESSAGE - 1)
    message = message.slice(0, last >= 0xd800 && last <= 0xdbff ? MAX_MESSAGE - 1 : MAX_MESSAGE)
  }
  return { error, message }
}

/**
 * POSTs body to path on this server: JSON, no credentials, keepalive
 * where Request has it (the request then outlives the worker). If that
 * fails it is tried once more without keepalive, in case the engine is
 * what refused it.
 */
async function post(net: Net, path: string, body: string): Promise<void> {
  const f = net.fetch
  if (!f) throw new ReferenceError('fetch is not available')
  const init: RequestInit = { method: 'POST', credentials: 'omit', headers: { 'Content-Type': 'application/json' }, body }
  if (!net.keepalive) {
    await f(path, init)
    return
  }
  try {
    await f(path, { ...init, keepalive: true })
  } catch {
    await f(path, init)
  }
}

/** The path of a receipt token's routes. The token is [A-Za-z0-9_-]{22} (payload.ts). */
const route = (token: string) => `/api/v1/receipts/${token}`

export type Reporter = {
  /** Sends one beacon for step, the first time it fails; nothing without a token. */
  fail(step: Step, err: unknown): void
  /** Values the beacon's message never carries (the title and body, once read). */
  hide(...values: string[]): void
  /** Resolves when the beacons sent so far are sent or dropped. */
  settled(): Promise<void>
}

/** The beacons of one push or one click, authorised by its receipt token. */
export function reporter(net: Net, token: string): Reporter {
  const sent = new Set<Step>()
  const pending: Promise<void>[] = []
  const hidden = token ? [token] : []
  return {
    fail(step, err) {
      if (!token || sent.has(step)) return
      sent.add(step)
      const { error, message } = describeError(err, hidden)
      // A beacon that fails is dropped: there is nobody else to tell.
      pending.push(post(net, `${route(token)}/failure`, JSON.stringify({ build: net.build, step, error, message })).catch(() => undefined))
    },
    hide(...values) {
      hidden.push(...values)
    },
    async settled() {
      await Promise.all(pending)
    },
  }
}

/**
 * That the person closed a notification of a repeats group (group.ts):
 * the server sends nothing more of the group to this device until it
 * ends. Throws when it cannot be sent.
 */
export async function sendClosed(net: Net, token: string): Promise<void> {
  if (!token) return
  await post(net, `${route(token)}/closed`, JSON.stringify({ build: net.build }))
}

/**
 * The receipt: that this push arrived, and this worker's build. Resolves
 * either way; a failure is reported (step receipt), best effort, since a
 * receipt that cannot go usually means the beacon cannot either.
 */
export async function sendReceipt(net: Net, token: string, report: Reporter): Promise<void> {
  if (!token) return
  try {
    await post(net, route(token), JSON.stringify({ build: net.build }))
  } catch (err) {
    report.fail('receipt', err)
  }
}
