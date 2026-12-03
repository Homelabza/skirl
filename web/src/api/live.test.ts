// SPDX-License-Identifier: AGPL-3.0-only

import { QueryClient, QueryObserver } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { AFFECTS, applyChange, HIDDEN_FOR, POLL_EVERY, pollWhileDown, refetchAfterHidden } from './live.ts'
import { SPACING } from './spacing.ts'

/** A client with a page showing keys; fetched() says how often each was fetched since. */
function shown(keys: unknown[][]) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: 10_000 } } })
  const count = new Map<string, number>()
  const stops = keys.map((k) =>
    new QueryObserver(qc, {
      queryKey: k,
      queryFn: async () => {
        count.set(JSON.stringify(k), (count.get(JSON.stringify(k)) ?? 0) + 1)
        return { k }
      },
    }).subscribe(() => {}),
  )
  const fetched = () => {
    const out: unknown[][] = []
    for (const [k, n] of count) if (n > 1) out.push(JSON.parse(k) as unknown[])
    return out
  }
  return { qc, fetched, times: (k: unknown[]) => count.get(JSON.stringify(k)) ?? 0, stop: () => stops.forEach((s) => s()) }
}

beforeEach(() => {
  vi.useFakeTimers()
})

afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

const settle = () => vi.advanceTimersByTimeAsync(SPACING.gather + SPACING.shown.cap + 100)

describe('a changed event', () => {
  it('refetches the lists that show it', async () => {
    const page = shown([['tokens', ''], ['admin', 'tokens'], ['devices']])
    await vi.advanceTimersByTimeAsync(10)
    applyChange(page.qc, { what: 'tokens' })
    await settle()
    expect(page.fetched()).toEqual([
      ['tokens', ''],
      ['admin', 'tokens'],
    ])
    page.stop()
  })

  it("narrows a topic's own lists to that topic", async () => {
    const page = shown([['access', 'ops'], ['access', 'dev'], ['topic', 'ops']])
    await vi.advanceTimersByTimeAsync(10)
    applyChange(page.qc, { what: 'access', topic: 'Ops' })
    await settle()
    expect(page.fetched()).toEqual([
      ['access', 'ops'],
      ['topic', 'ops'],
    ])
    page.stop()
  })

  it('ignores what it does not know', async () => {
    const page = shown([['tokens', ''], ['devices']])
    await vi.advanceTimersByTimeAsync(10)
    applyChange(page.qc, { what: 'something-new' })
    await settle()
    expect(page.fetched()).toEqual([])
    page.stop()
  })

  // RC1: Diagnostics' cards, Overview's line and the Admin count come from
  // the server checks' answer, which counts the device list and the
  // deliveries as they are now: it is refetched with them.
  it('refetches the server checks with the lists they count', async () => {
    for (const what of ['people', 'devices', 'deliveries', 'messages', 'settings']) {
      const page = shown([['admin', 'diagnostics']])
      await vi.advanceTimersByTimeAsync(10)
      applyChange(page.qc, { what })
      await settle()
      expect(page.fetched(), what).toEqual([['admin', 'diagnostics']])
      page.stop()
    }
  })

  // Every name the server sends (internal/api/live.go) has lists here.
  it('knows every change the server announces', () => {
    for (const what of ['people', 'tokens', 'devices', 'deliveries', 'topics', 'access', 'scheduled', 'messages', 'templates', 'settings', 'quiet', 'diagnostics']) {
      expect(AFFECTS[what]?.length, what).toBeGreaterThan(0)
    }
  })
})

describe('while the stream is down', () => {
  it('polls what is on screen every 30 s, and stops when it is back', async () => {
    const page = shown([['devices']])
    await vi.advanceTimersByTimeAsync(10)
    const poll = pollWhileDown(page.qc)
    poll.start()
    poll.start() // a second error does not start a second timer
    await vi.advanceTimersByTimeAsync(POLL_EVERY * 2 + 100)
    expect(page.times(['devices'])).toBe(3) // the first load, two polls
    poll.stop()
    await vi.advanceTimersByTimeAsync(POLL_EVERY * 3)
    expect(page.times(['devices'])).toBe(3)
    page.stop()
  })
})

describe('a tab shown again', () => {
  function fakeDocument() {
    const doc = new EventTarget() as EventTarget & { visibilityState: string }
    doc.visibilityState = 'visible'
    vi.stubGlobal('document', doc)
    return (state: string) => {
      doc.visibilityState = state
      doc.dispatchEvent(new Event('visibilitychange'))
    }
  }

  it('refetches after more than a minute hidden, not after less', async () => {
    const show = fakeDocument()
    let now = 0
    const page = shown([['devices']])
    await vi.advanceTimersByTimeAsync(10)
    const remove = refetchAfterHidden(page.qc, () => now)
    show('hidden')
    now += HIDDEN_FOR - 1000
    show('visible')
    await vi.advanceTimersByTimeAsync(100)
    expect(page.times(['devices'])).toBe(1)
    show('hidden')
    now += HIDDEN_FOR + 1000
    show('visible')
    await vi.advanceTimersByTimeAsync(SPACING.shown.every + 100)
    expect(page.times(['devices'])).toBe(2)
    remove()
    show('hidden')
    now += HIDDEN_FOR * 2
    show('visible')
    await vi.advanceTimersByTimeAsync(SPACING.shown.cap + 100)
    expect(page.times(['devices'])).toBe(2)
    page.stop()
  })
})
