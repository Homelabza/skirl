// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from 'vitest'
import { askBuild, takeOverAtOnce } from './worker.ts'

// docs/specs/T5.md, section 2: the app updates the worker when opened. A
// new worker takes over at once when the one running is not this page's
// build, or the server says this device's worker is old; otherwise "New
// version — reload" offers it, as before.

describe('a new worker', () => {
  it('takes over at once from a worker of another build than the page', () => {
    expect(takeOverAtOnce('mhw7c3p0', 'mhx2k9q1', false)).toBe(true)
  })

  it('takes over at once from a worker that does not say its build (an older one)', () => {
    expect(takeOverAtOnce(null, 'mhx2k9q1', false)).toBe(true)
  })

  it('takes over at once when the server says the device needs to update', () => {
    expect(takeOverAtOnce('mhx2k9q1', 'mhx2k9q1', true)).toBe(true)
  })

  it('waits for "New version — reload" when the running worker is this page’s build', () => {
    expect(takeOverAtOnce('mhx2k9q1', 'mhx2k9q1', false)).toBe(false)
  })
})

/** A worker that answers skirl-version on the port it is given, as sw.ts does (contract 5). */
function fakeWorker(answer: unknown, delayMs = 0) {
  const asked: unknown[] = []
  return {
    asked,
    worker: {
      postMessage(msg: unknown, transfer: MessagePort[]) {
        asked.push(msg)
        if (answer !== undefined) setTimeout(() => transfer[0].postMessage(answer), delayMs)
      },
    } as unknown as ServiceWorker,
  }
}

describe('askBuild', () => {
  it('asks with skirl-version and returns the build', async () => {
    const w = fakeWorker({ build: 'mhx2k9q1' })
    expect(await askBuild(w.worker, 1000)).toBe('mhx2k9q1')
    expect(w.asked).toEqual([{ type: 'skirl-version' }])
  })

  it('returns null when the worker does not answer in time, or answers nothing usable', async () => {
    expect(await askBuild(fakeWorker(undefined).worker, 50)).toBeNull()
    expect(await askBuild(fakeWorker({ build: 'x' }, 200).worker, 50)).toBeNull()
    expect(await askBuild(fakeWorker({ nope: 1 }).worker, 1000)).toBeNull()
    expect(await askBuild(null)).toBeNull()
  })
})
