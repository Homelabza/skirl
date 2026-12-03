// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it, vi } from 'vitest'
import { ApiError } from '../api/client.ts'
import F from '../api/fixtures/contract4.json'
import type { Delivery, Device } from '../api/types.ts'
import type { Facts } from './selfTest.ts'
import { runSelfTest, type SelfTestEnv, sameKey } from './selfTestRun.ts'

// docs/specs/T5.md, section 3: what "Check this device" does on the
// device, step by step, with the browser and the server stood in for.

const device = F.deviceCurrent as Device
const KEY = F.pushKey.public_key
const keyBytes = (s: string) => Uint8Array.from(atob(s.replace(/-/g, '+').replace(/_/g, '/') + '='.repeat((4 - (s.length % 4)) % 4)), (c) => c.charCodeAt(0)).buffer

function env(over: Partial<SelfTestEnv> = {}): SelfTestEnv {
  return {
    permission: () => ({ state: 'granted', unblock: '' }),
    subscription: async () => ({ endpoint: 'https://push.example.com/abc', key: keyBytes(KEY) }),
    pushKey: async () => F.pushKey,
    devices: async () => [device],
    sha256: async () => device.endpoint_hash,
    workerBuild: async () => F.pushKey.worker_build,
    update: async () => false,
    sendTest: async () => F.deliverySent as Delivery,
    now: () => 5000,
    ...over,
  }
}

async function run(e: SelfTestEnv): Promise<{ last: Facts; seen: Facts[] }> {
  const seen: Facts[] = []
  const last = await runSelfTest(e, (f) => seen.push(f))
  return { last, seen }
}

describe('Check this device: the run', () => {
  it('goes through every step and sends the test to this device', async () => {
    const sendTest = vi.fn(async () => F.deliverySent as Delivery)
    const { last, seen } = await run(env({ sendTest }))
    expect(last).toMatchObject({
      done: true,
      permission: { state: 'granted' },
      subscription: { state: 'ok', device: { id: device.id } },
      worker: { state: 'ok', build: 'mhx2k9q1', expected: 'mhx2k9q1' },
      test: { state: 'sent', at: 5000, delivery: { id: 41 } },
    })
    expect(sendTest).toHaveBeenCalledWith(device.id)
    // Each step is reported as it goes, so the page shows it waiting.
    expect(seen.map((f) => f.subscription?.state)).toContain('checking')
    expect(seen.map((f) => f.worker?.state)).toContain('asking')
    expect(seen.map((f) => f.test?.state)).toContain('sending')
  })

  it('stops before the subscription when notifications are not allowed, but still checks the worker', async () => {
    const sendTest = vi.fn()
    const { last } = await run(env({ permission: () => ({ state: 'denied', unblock: 'x' }), sendTest }))
    expect(last.subscription).toBeUndefined()
    expect(last.worker?.state).toBe('ok')
    expect(last.test).toBeUndefined()
    expect(sendTest).not.toHaveBeenCalled()
  })

  it('finds a missing subscription, another key, an unknown device and a dropped one', async () => {
    expect((await run(env({ subscription: async () => null }))).last.subscription).toEqual({ state: 'none' })
    expect((await run(env({ subscription: async () => ({ endpoint: 'e', key: new Uint8Array([4, 1, 2]).buffer }) }))).last.subscription).toEqual({ state: 'other-key' })
    expect((await run(env({ devices: async () => [] }))).last.subscription).toEqual({ state: 'unknown' })
    expect((await run(env({ devices: async () => [{ ...device, state: 'failing' }] }))).last.subscription).toEqual({ state: 'gone' })
    const { last } = await run(env({ devices: async () => [] }))
    expect(last.test).toBeUndefined()
  })

  it('says what the server answered when it could not check', async () => {
    const { last } = await run(env({ pushKey: async () => Promise.reject(new ApiError(503, 50390, 'Push notifications are off on this server.', null)) }))
    expect(last.subscription).toEqual({ state: 'error', text: 'Push notifications are off on this server.' })
    const offline = await run(env({ devices: async () => Promise.reject(new TypeError('Failed to fetch')) }))
    expect(offline.last.subscription).toEqual({ state: 'error', text: 'The server did not answer. Check the connection and try again.' })
  })

  it('updates a worker older than the server, and says so', async () => {
    const builds = ['mhw7c3p0', 'mhx2k9q1']
    const update = vi.fn(async () => true)
    const { last, seen } = await run(env({ workerBuild: async () => builds.shift() ?? null, update }))
    expect(update).toHaveBeenCalledOnce()
    expect(seen.map((f) => f.worker)).toContainEqual({ state: 'updating', from: 'mhw7c3p0', to: 'mhx2k9q1' })
    expect(last.worker).toEqual({ state: 'ok', build: 'mhx2k9q1', expected: 'mhx2k9q1', updated: { from: 'mhw7c3p0' } })
  })

  it('updates a worker that does not say its build (one from before this version)', async () => {
    const builds: (string | null)[] = [null, 'mhx2k9q1']
    const { last } = await run(env({ workerBuild: async () => builds.shift() ?? null, update: async () => true }))
    expect(last.worker).toEqual({ state: 'ok', build: 'mhx2k9q1', expected: 'mhx2k9q1', updated: { from: null } })
  })

  it('reports a worker still old after the update, and still sends the test', async () => {
    const { last } = await run(env({ workerBuild: async () => 'mhw7c3p0', update: async () => false }))
    expect(last.worker).toEqual({ state: 'old', build: 'mhw7c3p0', expected: 'mhx2k9q1' })
    expect(last.test?.state).toBe('sent')
  })

  it('takes any build when the server does not say its own', async () => {
    const update = vi.fn(async () => false)
    const { last } = await run(env({ pushKey: async () => ({ public_key: KEY }), update }))
    expect(last.worker).toEqual({ state: 'ok', build: 'mhx2k9q1', expected: '' })
    expect(update).not.toHaveBeenCalled()
  })

  it('reports no worker', async () => {
    expect((await run(env({ workerBuild: async () => 'none' }))).last.worker).toEqual({ state: 'none' })
  })

  it("says the server's answer when the test could not be sent", async () => {
    const { last } = await run(env({ sendTest: async () => Promise.reject(new ApiError(429, 42901, 'too many', 40)) }))
    expect(last.test).toEqual({ state: 'error', at: 5000, text: 'The server is limiting requests for a moment. Try again in 40 seconds.' })
  })
})

describe('sameKey', () => {
  it("compares the subscription's key with the server's", () => {
    expect(sameKey(keyBytes(KEY), KEY)).toBe(true)
    expect(sameKey(new Uint8Array([1, 2, 3]).buffer, KEY)).toBe(false)
    // A browser that does not report the key: taken to match.
    expect(sameKey(null, KEY)).toBe(true)
  })
})
