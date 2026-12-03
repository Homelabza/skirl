// SPDX-License-Identifier: AGPL-3.0-only

// docs/specs/RC6.md, section 2, items 1 and 2: the app spaces its own
// refetching, and fires nothing while the request gate is closed.

import { InfiniteQueryObserver, QueryClient, QueryObserver } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { api, limitedUntil, sendWith } from './client.ts'
import { applyChange } from './live.ts'
import { refetchLists } from './queries.ts'
import { BACKGROUND, SPACING, spacing } from './spacing.ts'

type Page = { qc: QueryClient; starts: number[]; stop: () => void }

/** A page showing the admin devices list; its fetches take `takes` ms. */
function page(opts: { takes?: number; meta?: Record<string, unknown>; qc?: QueryClient } = {}): Page {
  const qc = opts.qc ?? new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: 10_000 } } })
  const starts: number[] = []
  const stop = new QueryObserver(qc, {
    queryKey: ['admin', 'devices'],
    queryFn: async () => {
      starts.push(Date.now())
      await new Promise((r) => setTimeout(r, opts.takes ?? 10))
      return { n: starts.length }
    },
    meta: opts.meta,
  }).subscribe(() => {})
  return { qc, starts, stop }
}

const t0 = new Date('2026-12-03T10:00:00Z').getTime()

beforeEach(() => {
  vi.useFakeTimers({ now: t0 })
})

afterEach(async () => {
  await vi.advanceTimersByTimeAsync(120_000) // the gate open again for the next test
  vi.useRealTimers()
})

/** The page after its first load, ready for changes. */
async function loaded(p: Page) {
  await vi.advanceTimersByTimeAsync(5000)
  p.starts.length = 0
  return Date.now()
}

describe('a change on screen', () => {
  it('is answered by one refetch, its second word included', async () => {
    const p = page()
    const at = await loaded(p)
    applyChange(p.qc, { what: 'devices' })
    await vi.advanceTimersByTimeAsync(1000)
    applyChange(p.qc, { what: 'devices' }) // the server's window: a second later
    await vi.advanceTimersByTimeAsync(10_000)
    expect(p.starts.map((s) => s - at)).toEqual([SPACING.gather])
    p.stop()
  })

  it('that comes during the interval gets one refetch at its end: the last is never lost', async () => {
    const p = page()
    const at = await loaded(p)
    applyChange(p.qc, { what: 'devices' })
    await vi.advanceTimersByTimeAsync(1500) // the first refetch is done
    applyChange(p.qc, { what: 'devices' })
    applyChange(p.qc, { what: 'devices' })
    await vi.advanceTimersByTimeAsync(10_000)
    expect(p.starts.map((s) => s - at)).toEqual([SPACING.gather, SPACING.gather + SPACING.shown.every])
    p.stop()
  })

  it('while changes keep coming: the interval grows to its cap, and returns once they stop', async () => {
    const p = page()
    const at = await loaded(p)
    for (let i = 0; i < 150; i++) {
      applyChange(p.qc, { what: 'deliveries' })
      await vi.advanceTimersByTimeAsync(200)
    }
    const gaps = p.starts.slice(1).map((s, i) => s - p.starts[i])
    expect(p.starts[0] - at).toBe(SPACING.gather)
    expect(gaps[0]).toBe(SPACING.shown.every)
    expect(new Set(gaps.slice(1))).toEqual(new Set([SPACING.shown.cap]))
    // 30 s of changes: 1 + 1 + 28 s at the cap.
    expect(p.starts.length).toBeLessThanOrEqual(2 + Math.ceil(28_000 / SPACING.shown.cap))
    // Quiet, then changes again: back to two seconds.
    await vi.advanceTimersByTimeAsync(SPACING.shown.cap * 2)
    p.starts.length = 0
    const again = Date.now()
    applyChange(p.qc, { what: 'deliveries' })
    await vi.advanceTimersByTimeAsync(SPACING.gather + 100)
    applyChange(p.qc, { what: 'deliveries' })
    await vi.advanceTimersByTimeAsync(10_000)
    expect(p.starts.map((s) => s - again)).toEqual([SPACING.gather, SPACING.gather + SPACING.shown.every])
    p.stop()
  })

  it('is asked after it: a fetch under way, asked before, lands, then the list is asked again', async () => {
    const p = page({ takes: 3000 })
    await loaded(p)
    void p.qc.refetchQueries({ queryKey: ['admin', 'devices'] }) // under way for 3 s
    await vi.advanceTimersByTimeAsync(500)
    const change = Date.now()
    applyChange(p.qc, { what: 'devices' })
    await vi.advanceTimersByTimeAsync(20_000)
    expect(p.starts).toHaveLength(2)
    expect(p.starts[1]).toBeGreaterThan(change)
    expect(p.starts[1]).toBeGreaterThanOrEqual(p.starts[0] + 3000) // not joined, not cancelled
    p.stop()
  })

  it('needs nothing more when a fetch asked after it is under way', async () => {
    const p = page({ takes: 2000 })
    await loaded(p)
    applyChange(p.qc, { what: 'devices' })
    void p.qc.refetchQueries({ queryKey: ['admin', 'devices'] }) // Try again, at once
    await vi.advanceTimersByTimeAsync(20_000)
    expect(p.starts).toHaveLength(1)
    p.stop()
  })

  it('shown only as a count elsewhere: paced at the slower rate', async () => {
    const p = page({ meta: BACKGROUND })
    const at = await loaded(p)
    for (let i = 0; i < 60; i++) {
      applyChange(p.qc, { what: 'deliveries' })
      await vi.advanceTimersByTimeAsync(500)
    }
    await vi.advanceTimersByTimeAsync(5000) // the last change's refetch
    expect(p.starts.map((s) => s - at)).toEqual([SPACING.gather, SPACING.gather + SPACING.background.every, SPACING.gather + 3 * SPACING.background.every])
    p.stop()
  })

  // The delivery log scrolled down three pages asks for all three again on
  // each refetch: paced by its pages, it asks no more than a list of one.
  it('loaded page by page: no more requests than a list of one page', async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: 10_000 } } })
    const asked: number[] = []
    const log = new InfiniteQueryObserver(qc, {
      queryKey: ['admin', 'log', {}],
      queryFn: async ({ pageParam }) => {
        asked.push(Date.now())
        return { rows: [], next: pageParam < 2 ? pageParam + 1 : 0 }
      },
      initialPageParam: 0,
      getNextPageParam: (last: { next: number }) => last.next || undefined,
    })
    const stop = log.subscribe(() => {})
    await vi.advanceTimersByTimeAsync(10)
    await log.fetchNextPage()
    await log.fetchNextPage()
    expect(qc.getQueryData<{ pages: unknown[] }>(['admin', 'log', {}])?.pages).toHaveLength(3)
    const one = page()
    await loaded(one)
    asked.length = 0
    for (let i = 0; i < 300; i++) {
      applyChange(qc, { what: 'deliveries' })
      applyChange(one.qc, { what: 'deliveries' })
      await vi.advanceTimersByTimeAsync(200)
    }
    expect(asked.length).toBeLessThanOrEqual(one.starts.length + 3)
    expect(asked.length).toBeGreaterThan(0)
    stop()
    one.stop()
  })
})

// A topics event (a message to a new topic the person now has: the stream
// cannot bring it) and a reconnect are answered within half a second of the
// list's last fetch, not at the interval: e2e/flows.spec.ts wants the
// message in the inbox within a second.
describe('the topic set changing', () => {
  it('is answered soon, still asked after it', async () => {
    const p = page({ takes: 50 })
    await loaded(p)
    applyChange(p.qc, { what: 'devices' })
    await vi.advanceTimersByTimeAsync(SPACING.gather + 100) // fetched just now
    const at = Date.now()
    refetchLists(p.qc)
    await vi.advanceTimersByTimeAsync(5000)
    expect(p.starts).toHaveLength(2)
    expect(p.starts[1] - at).toBeLessThanOrEqual(SPACING.soon)
    p.stop()
  })
})

describe('a change nobody is looking at', () => {
  it('marks the list stale, and fetches nothing until a page shows it', async () => {
    const p = page()
    await loaded(p)
    p.stop() // the page is left: the list stays cached
    applyChange(p.qc, { what: 'devices' })
    await vi.advanceTimersByTimeAsync(10_000)
    expect(p.starts).toEqual([])
    expect(p.qc.getQueryState(['admin', 'devices'])?.isInvalidated).toBe(true)
    const back = page({ qc: p.qc }) // shown again: fetched at once
    await vi.advanceTimersByTimeAsync(100)
    expect(back.starts).toHaveLength(1)
    back.stop()
  })

  it('in a hidden tab: fetched once when the tab is shown', async () => {
    const doc = Object.assign(new EventTarget(), { visibilityState: 'visible' as DocumentVisibilityState })
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: 10_000 } } })
    spacing(qc, doc)
    const p = page({ qc })
    await loaded(p)
    doc.visibilityState = 'hidden'
    doc.dispatchEvent(new Event('visibilitychange'))
    for (let i = 0; i < 20; i++) {
      applyChange(qc, { what: 'deliveries' })
      await vi.advanceTimersByTimeAsync(500)
    }
    expect(p.starts).toEqual([])
    doc.visibilityState = 'visible'
    doc.dispatchEvent(new Event('visibilitychange'))
    await vi.advanceTimersByTimeAsync(10_000)
    expect(p.starts).toHaveLength(1)
    p.stop()
  })
})

describe('while the request gate is closed', () => {
  it('fires nothing; once it opens, the requests that waited go first', async () => {
    const sent: { t: number; path: string }[] = []
    let refuse = 1
    sendWith(async (url) => {
      sent.push({ t: Date.now(), path: url })
      if (refuse-- > 0) return new Response('{"code":42901,"http":429,"error":"limit reached: too many requests"}', { status: 429, headers: { 'Retry-After': '3' } })
      return new Response('{}', { status: 200 })
    })
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const stop = new QueryObserver(qc, { queryKey: ['admin', 'devices'], queryFn: ({ signal }) => api('/admin/devices', { signal }) }).subscribe(() => {})
    await vi.advanceTimersByTimeAsync(10) // its first load: refused, the gate closes for 3 s
    expect(limitedUntil()).toBeGreaterThan(Date.now())
    const asked = Date.now()
    void api('/topics') // the person opens something meanwhile
    applyChange(qc, { what: 'devices' })
    await vi.advanceTimersByTimeAsync(2900)
    expect(sent.map((s) => s.path)).toEqual(['/api/v1/admin/devices'])
    await vi.advanceTimersByTimeAsync(5000)
    // At 3 s: the waiting requests in the order they came (the refused one
    // first), and only then the spaced refetch, which is asked after the change.
    expect(sent.map((s) => s.path)).toEqual(['/api/v1/admin/devices', '/api/v1/admin/devices', '/api/v1/topics', '/api/v1/admin/devices'])
    expect(sent[1].t - asked).toBeGreaterThanOrEqual(2990)
    expect(sent[3].t).toBeGreaterThanOrEqual(sent[2].t)
    stop()
    sendWith((input, init) => fetch(input, init))
  })
})
