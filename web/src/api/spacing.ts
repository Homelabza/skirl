// SPDX-License-Identifier: AGPL-3.0-only

// The app's own refetching, spaced (docs/specs/RC6.md, section 2). On a
// burst of messages the server says "deliveries changed" twice a second
// to every admin tab, and each said refetch eight lists at once: one
// person's three tabs asked 600 times a minute where the allowance gives
// back 120, and the pages they were waiting for were refused with the rest
// (api/burst.test.ts measures it).
//
// Everything the app refetches by itself comes here: the stream's change
// events (live.ts), its hello, its reconnects and its topics events, the
// counts after a live message (queries.ts), the poll while the stream is
// down and the refetch of a tab shown again. Per query:
//
// - Nobody is looking at it (no page mounts it, or the tab is hidden): it
//   is marked stale, not fetched; it is fetched when a page shows it, or
//   when the tab is shown again.
// - On screen: one refetch, GATHER after the change at the soonest (the
//   server's own second word on a change, a second after its first, is
//   answered by the same refetch), and at most one per interval: two
//   seconds, growing while changes keep coming, up to three, and back to
//   two once an interval passes without one. A change during the interval
//   gets one refetch at its end, so the last change is never lost. Lists
//   seen only as a count elsewhere (the Admin count, the notifications
//   card, meta BACKGROUND) are paced at 10 seconds, up to 30.
// - The topic set changing (a topics event) and the stream (re)opening are
//   answered sooner, half a second after a list's last fetch at the latest:
//   what they bring is nowhere else, and the server sends them for what a
//   person did, not per message.
// - Each refetch is asked after the change it answers: a fetch under way
//   that was asked before it lands, and the list is asked again after it.
// - Nothing is fetched while the request gate is closed (client.ts); what
//   is due goes once it opens, after the requests that waited for it. For
//   a minute after a 429 the allowance is short (someone else of the
//   person's may be using it: a script with their token, another device),
//   and a list is refetched at most every 15 seconds, so it comes back.
//
// The oldest a list on screen can be while changes keep coming: the
// interval's cap (3 s) and one answer's time, plus any wait at the gate.

import type { Query, QueryClient, QueryFilters } from '@tanstack/react-query'
import { allowanceShort, limitedUntil, whenOpen } from './client.ts'

export type Pace = { every: number; cap: number }

export const SPACING = {
  /** A change is answered this long after it at the soonest (internal/api/live.go's window, and a little). */
  gather: 1200,
  /** How much the interval grows each time changes kept coming through it. */
  growth: 2,
  shown: { every: 2000, cap: 3000 } as Pace,
  background: { every: 10_000, cap: 30_000 } as Pace,
  /** While the allowance is short (a 429 in the last minute, client.ts): at most one refetch of a list this often. */
  short: 15_000,
  /** The topic set changed, or the stream (re)opened: the lists are asked again this soon after their last fetch. */
  soon: 500,
}

/**
 * Why a list is asked for again: a change event ('change': gathered, then
 * spaced); something else that can come at any rate ('stale': a live
 * message while a fetch was under way, a delete, a mark-all, the poll;
 * spaced); or the topic set changing or the stream opening ('soon': a
 * topics event or a reconnect, which the server sends for what the person
 * or an admin did, never per message: what is new is nowhere else, so it
 * is asked for half a second after the last fetch at the latest).
 */
export type Ask = 'change' | 'stale' | 'soon'

/** The meta of an observer that shows its query only as a count elsewhere. */
export const BACKGROUND = { background: true } as const

/** What is read of the document: whether the tab is shown, and when that changes. */
export type Shown = Pick<Document, 'visibilityState' | 'addEventListener' | 'removeEventListener'>

type Slot = {
  /** When the query's last fetch started, whoever asked for it. */
  started: number
  /** The earliest change no fetch asked after it has answered; null: none. */
  since: number | null
  /** Not fetched before this (the gather). */
  notBefore: number
  /** The latest change. */
  last: number
  every: number
  /** Asked 'soon': the interval is SPACING.soon until the next fetch. */
  soon: boolean
  timer?: ReturnType<typeof setTimeout>
  /** When the timer fires. */
  at: number
  /** Waiting for the gate. */
  held?: boolean
}

class Spacing {
  private readonly slots = new Map<string, Slot>()
  private readonly qc: QueryClient
  private readonly doc: Shown | null

  constructor(qc: QueryClient, doc: Shown | null) {
    this.qc = qc
    this.doc = doc
    qc.getQueryCache().subscribe((e) => {
      if (e.type === 'updated' && e.action.type === 'fetch') this.slot(e.query).started = Date.now()
      if (e.type === 'removed') {
        clearTimeout(this.slots.get(e.query.queryHash)?.timer)
        this.slots.delete(e.query.queryHash)
      }
    })
    // Shown again: what changed meanwhile.
    doc?.addEventListener('visibilitychange', () => {
      if (this.hidden()) return
      for (const q of qc.getQueryCache().findAll({ type: 'active' })) if (q.state.isInvalidated) this.ask(q, 'stale')
    })
  }

  private hidden(): boolean {
    return this.doc?.visibilityState === 'hidden'
  }

  private slot(q: Query): Slot {
    let s = this.slots.get(q.queryHash)
    if (!s) {
      s = { started: 0, since: null, notBefore: 0, last: 0, every: this.pace(q).every, soon: false, at: 0 }
      this.slots.set(q.queryHash, s)
    }
    return s
  }

  /** Background when every observer that fetches it says so. */
  private pace(q: Query): Pace {
    const fetching = q.observers.filter((o) => o.options.enabled !== false)
    return fetching.length > 0 && fetching.every((o) => o.options.meta?.background === true) ? SPACING.background : SPACING.shown
  }

  /** q changed (why: see Ask). */
  ask(q: Query, why: Ask) {
    q.invalidate() // stale: whoever shows it next fetches it
    if (!q.isActive() || this.hidden()) return
    const s = this.slot(q)
    const now = Date.now()
    if (now - s.last >= s.every) s.every = this.pace(q).every // a quiet interval: back to the start
    s.last = now
    if (s.since === null) {
      s.since = now
      s.notBefore = why === 'change' ? now + SPACING.gather : now
    }
    if (why === 'soon') {
      s.soon = true
      s.notBefore = now
    }
    this.arm(q, s)
  }

  /** Sets the timer for q's next fetch, or brings it forward. */
  private arm(q: Query, s: Slot) {
    if (s.held) return
    const now = Date.now()
    const base = s.soon ? SPACING.soon : s.every
    const every = (allowanceShort(now) ? Math.max(base, SPACING.short) : base) * pagesOf(q)
    const at = Math.max(s.started + every, s.notBefore, now)
    if (s.timer !== undefined) {
      if (s.at <= at) return
      clearTimeout(s.timer)
    }
    s.at = at
    s.timer = setTimeout(() => this.fire(q, s), at - now)
  }

  private fire(q: Query, s: Slot) {
    s.timer = undefined
    if (s.since === null) return
    if (limitedUntil() !== 0) {
      s.held = true
      whenOpen(() => {
        s.held = false
        this.fire(q, s)
      })
      return
    }
    if (!q.isActive() || this.hidden()) {
      s.since = null // stale already; fetched when shown
      s.soon = false
      return
    }
    const now = Date.now()
    if (q.state.fetchStatus !== 'idle') {
      if (s.started >= s.since) {
        s.since = null // asked after the change: it answers it
        s.soon = false
        return
      }
      // Asked before the change: it lands, then the list is asked again.
      s.timer = undefined
      setTimeout(() => this.arm(q, s), 100)
      return
    }
    if (!s.soon && s.started > 0 && now - s.started < s.every * pagesOf(q) * 2) s.every = Math.min(s.every * SPACING.growth, this.pace(q).cap)
    s.since = null
    s.soon = false
    void this.qc.refetchQueries({ queryKey: q.queryKey, exact: true, type: 'active' }, { cancelRefetch: false })
  }
}

/**
 * How many pages a refetch of q asks for: a list loaded page by page (the
 * delivery log, a long message list) asks again for every page it holds.
 * Its interval is that many times as long, so it asks no more often than a
 * list of one page.
 */
function pagesOf(q: Query): number {
  return Math.max(1, (q.state.data as { pages?: unknown[] } | undefined)?.pages?.length ?? 1)
}

const spacings = new WeakMap<QueryClient, Spacing>()

/** qc's spacing; doc: the document whose visibility counts (the page's, unless a test gives one). */
export function spacing(qc: QueryClient, doc?: Shown | null): Spacing {
  let s = spacings.get(qc)
  if (!s) {
    s = new Spacing(qc, doc !== undefined ? doc : typeof document === 'undefined' ? null : document)
    spacings.set(qc, s)
  }
  return s
}

/** Refetches, spaced, every query filters match (why: see Ask). */
export function refetchSpaced(qc: QueryClient, filters: QueryFilters, why: Ask = 'stale') {
  const s = spacing(qc)
  for (const q of qc.getQueryCache().findAll(filters)) s.ask(q, why)
}
