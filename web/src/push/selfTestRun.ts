// SPDX-License-Identifier: AGPL-3.0-only

// Runs "Check this device" up to sending the test (push/selfTest.ts says
// what each fact means; the page follows the test from there). Everything
// it asks of the browser and the server goes through SelfTestEnv, so the
// steps can be tested without either.

import { ApiError } from '../api/client.ts'
import type { Delivery, Device, PushKey } from '../api/types.ts'
import { errorText } from '../lib/errors.ts'
import type { Facts, PermissionFact, SubscriptionFact, WorkerFact } from './selfTest.ts'

export type SelfTestEnv = {
  permission: () => PermissionFact
  /** This browser's push subscription: its endpoint, and the key it was made with (null: not reported). */
  subscription: () => Promise<{ endpoint: string; key: ArrayBuffer | null } | null>
  pushKey: () => Promise<PushKey>
  devices: () => Promise<Device[]>
  sha256: (s: string) => Promise<string>
  /** The running worker's build; null when it did not answer in time, 'none' when there is no worker. */
  workerBuild: () => Promise<string | null | 'none'>
  /** Looks for a new worker and lets it take over at once; whether one did. */
  update: () => Promise<boolean>
  sendTest: (deviceId: number) => Promise<Delivery>
  now: () => number
}

function fromBase64url(s: string): Uint8Array {
  const bin = atob(s.replace(/-/g, '+').replace(/_/g, '/') + '='.repeat((4 - (s.length % 4)) % 4))
  return Uint8Array.from(bin, (c) => c.charCodeAt(0))
}

/** Whether a subscription was made with this key; one whose key the browser does not report is taken to be. */
export function sameKey(key: ArrayBuffer | null, serverKey: string): boolean {
  if (!key) return true
  const a = new Uint8Array(key)
  const b = fromBase64url(serverKey)
  return a.length === b.length && a.every((v, i) => v === b[i])
}

/** An answer from the server, or a failed request, as the app words it; anything else by its own message. */
const text = (err: unknown) => (err instanceof ApiError || err instanceof TypeError || !(err instanceof Error) || !err.message ? errorText(err) : err.message)

async function checkSubscription(env: SelfTestEnv, key: PushKey): Promise<SubscriptionFact> {
  const sub = await env.subscription()
  if (!sub) return { state: 'none' }
  if (!sameKey(sub.key, key.public_key)) return { state: 'other-key' }
  const [hash, devices] = await Promise.all([env.sha256(sub.endpoint), env.devices()])
  const device = devices.find((d) => d.endpoint_hash === hash)
  if (!device) return { state: 'unknown' }
  if (device.state === 'failing') return { state: 'gone' }
  return { state: 'ok', device }
}

/** The worker's build against the server's; an older one (or one that does not say) is updated first. */
async function checkWorker(env: SelfTestEnv, expected: string, set: (w: WorkerFact) => void): Promise<WorkerFact> {
  const build = await env.workerBuild()
  if (build === 'none') return { state: 'none' }
  if (build !== null && (!expected || build === expected)) return { state: 'ok', build, expected }
  set({ state: 'updating', from: build, to: expected })
  await env.update().catch(() => false)
  const after = await env.workerBuild()
  if (after === 'none') return { state: 'none' }
  if (after !== null && (!expected || after === expected)) return after === build ? { state: 'ok', build: after, expected } : { state: 'ok', build: after, expected, updated: { from: build } }
  return { state: 'old', build: after, expected }
}

/**
 * Runs the steps in order and reports the facts after each (set). The
 * worker is checked whatever the permission; the test is sent only once
 * the permission and the subscription pass.
 */
export async function runSelfTest(env: SelfTestEnv, set: (f: Facts) => void): Promise<Facts> {
  let f: Facts = { done: false }
  const put = (next: Partial<Facts>) => {
    f = { ...f, ...next }
    set(f)
  }
  put({ permission: env.permission() })
  let key: PushKey | null = null
  if (f.permission?.state === 'granted') {
    put({ subscription: { state: 'checking' } })
    try {
      key = await env.pushKey()
      put({ subscription: await checkSubscription(env, key) })
    } catch (err) {
      put({ subscription: { state: 'error', text: text(err) } })
    }
  }
  put({ worker: { state: 'asking' } })
  try {
    const expected = key?.worker_build ?? (await env.pushKey().catch(() => null))?.worker_build ?? ''
    put({ worker: await checkWorker(env, expected, (worker) => put({ worker })) })
  } catch {
    put({ worker: { state: 'none' } })
  }
  const sub = f.subscription
  if (sub?.state === 'ok') {
    const at = env.now()
    put({ test: { state: 'sending', at } })
    try {
      put({ test: { state: 'sent', at, delivery: await env.sendTest(sub.device.id) } })
    } catch (err) {
      put({ test: { state: 'error', at, text: text(err) } })
    }
  }
  put({ done: true })
  return f
}
