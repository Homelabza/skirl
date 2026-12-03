// SPDX-License-Identifier: AGPL-3.0-only

// docs/specs/RC6.md, section 2: a burst of messages cannot make the app
// refuse its own person. The real client code (the QueryClient with
// main.tsx's defaults, events.ts' stream handlers, live.ts, queries.ts and
// the api client) in three tabs of one admin, against the model of the
// server in test/burstModel.ts, with the clock driven. The tabs are those
// of the incident: a topic, Admin → Diagnostics, Admin → Overview, each
// with the queries the page mounts (seen in a browser: the topic page asks
// for the setup state, the person, the topics, the topic, its messages, the
// devices, and the Admin count's diagnostics and admin devices; Diagnostics
// for the setup state, the person, the devices, the admin devices, the
// recent deliveries and the diagnostics; Overview for the setup state, the
// person, the devices, the overview, the diagnostics and the admin devices).
//
// BURST_REPORT=1 prints the measurements (requests per tab per minute, the
// allowance every 10 s, how old each list got).
//
// RC7: the same with grouping on, the owner's case (one Wazuh rule, one
// title, every message a repeat of the first), and what a repeat costs.

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { Pages } from './cache.ts'
import { BURST, BurstServer, openTab, type PageName, type Tab, tabModules } from '../test/burstModel.ts'
import type { Topic } from './types.ts'
import { SPACING } from './spacing.ts'

type AsOf = { messages: number; deliveries: number }
type Run = {
  perTabPerMinute: Record<string, number>
  refused: Record<string, number>
  byPath: Record<string, Record<string, number>>
  levels: number[]
  lowest: number
  /** The oldest each tab's lists were (ms), for what changed while it was open. */
  oldest: Record<string, Record<string, number>>
  /** How long a tab opened during the burst took to show the topic's messages (ms), or null if it never did. */
  opened: number | null
  /** How long after the last message each tab showed it, and its lists caught up (ms). */
  settled: Record<string, number>
  /** Per tab, the shortest time from a 429's answer to the tab's next request, as a share of its Retry-After (1: waited it out). */
  waited: Record<string, number>
}

const PAGES: [string, PageName][] = [
  ['topic', 'topic'],
  ['diagnostics', 'diagnostics'],
  ['overview', 'overview'],
]

/** What each list is as of: the answer's asOf (an object's, an array's first row's, a page's). */
function asOf(data: unknown): AsOf | null {
  if (!data || typeof data !== 'object') return null
  if (Array.isArray(data)) return (data[0] as { asOf?: AsOf } | undefined)?.asOf ?? null
  if ('pages' in data) return null // the messages: by the newest one shown
  return (data as { asOf?: AsOf }).asOf ?? null
}

/** The kinds of change a list shows (the server's lists, as internal/api reads them). */
const SHOWS: Record<string, (keyof AsOf)[]> = {
  devices: ['deliveries'],
  'admin,devices': ['deliveries'],
  'admin,diagnostics': ['deliveries', 'messages'],
  'admin,recent': ['deliveries', 'messages'],
  'admin,overview': ['deliveries', 'messages'],
}

/** How old tab's lists are now (ms behind the server), by key. */
function ages(server: BurstServer, tab: Tab, now: number): Record<string, number> {
  const out: Record<string, number> = {}
  for (const q of tab.qc.getQueryCache().getAll()) {
    if (q.getObserversCount() === 0) continue
    const key = (q.queryKey as unknown[]).filter((k) => typeof k === 'string').join(',')
    if (key === 'messages') {
      // What the server's list shows: a repeats group as its newest (RC7).
      const shown = new Set(((q.state.data as Pages | undefined)?.pages ?? []).flatMap((p) => p.messages.map((m) => m.seq)))
      const missing = server.rows().find((m) => !shown.has(m.seq))
      out[key] = missing && shown.size > 0 ? now - server.changes.messages[missing.seq - 1] : 0
      continue
    }
    const kinds = SHOWS[key]
    const a = asOf(q.state.data)
    if (!kinds || !a) continue
    let behind = 0
    for (const k of kinds) if (a[k] < server.changes[k].length) behind = Math.max(behind, now - server.changes[k][a[k]])
    out[key] = behind
  }
  return out
}

/** The owner's case (RC7): one Wazuh rule, every message with its title. */
const REPEAT = 'Integrity checksum changed.'

/**
 * Opens the three tabs, publishes count messages every gap ms, and
 * measures; drain: someone else of the person's takes the whole allowance
 * when the fourth tab opens; repeats: every message has one title, so all
 * are one group (RC7).
 */
async function burst(count: number, gap: number, drain = false, repeats = false): Promise<Run & { tabs: Tab[] }> {
  const server = new BurstServer()
  const stopLevels = server.sampleLevels()
  const tabs: Tab[] = []
  for (const [name, page] of PAGES) {
    tabs.push(await openTab(server, name, page, await tabModules(() => vi.resetModules())))
    await vi.advanceTimersByTimeAsync(200)
  }
  await vi.advanceTimersByTimeAsync(10_000)
  const start = Date.now()
  const oldest: Record<string, Record<string, number>> = {}
  const look = () => {
    for (const tab of tabs) {
      for (const [k, v] of Object.entries(ages(server, tab, Date.now()))) {
        oldest[tab.name] ??= {}
        oldest[tab.name][k] = Math.max(oldest[tab.name][k] ?? 0, v)
      }
    }
  }
  const watching = setInterval(look, 250)
  let opened: number | null = null
  let fourth: Tab | null = null
  const openAt = Math.floor(count / 2)
  for (let i = 0; i < count; i++) {
    server.publish(`file ${i} changed`, repeats ? REPEAT : undefined)
    if (i === openAt) {
      // A fourth tab opens the topic mid-burst.
      if (drain) server.drain()
      const at = Date.now()
      fourth = await openTab(server, 'fourth', 'topic', await tabModules(() => vi.resetModules()))
      const t = fourth
      const ready = () => (t.qc.getQueryData<Pages>(['messages', { topic: 'wazuh' }])?.pages.length ?? 0) > 0
      const poll = setInterval(() => {
        if (opened === null && ready()) opened = Date.now() - at
      }, 50)
      setTimeout(() => clearInterval(poll), 60_000)
    }
    await vi.advanceTimersByTimeAsync(gap)
  }
  const end = Date.now()
  // After the last message: when does each tab show it, and its lists catch up?
  const settled: Record<string, number> = {}
  for (let t = 0; t <= 30_000; t += 100) {
    for (const tab of tabs) {
      if (settled[tab.name] !== undefined) continue
      const a = ages(server, tab, Date.now())
      if (Object.values(a).every((v) => v === 0)) settled[tab.name] = Date.now() - end
    }
    await vi.advanceTimersByTimeAsync(100)
  }
  clearInterval(watching)
  stopLevels()
  const during = server.log.filter((e) => e.t >= start && e.t < end && e.tab !== 'fourth')
  const minutes = (end - start) / 60_000
  const perTabPerMinute: Record<string, number> = {}
  const refused: Record<string, number> = {}
  const byPath: Record<string, Record<string, number>> = {}
  for (const e of during) {
    perTabPerMinute[e.tab] = (perTabPerMinute[e.tab] ?? 0) + 1 / minutes
    if (e.status === 429) refused[e.tab] = (refused[e.tab] ?? 0) + 1
    byPath[e.tab] ??= {}
    byPath[e.tab][e.path] = (byPath[e.tab][e.path] ?? 0) + 1
  }
  for (const k of Object.keys(perTabPerMinute)) perTabPerMinute[k] = Math.round(perTabPerMinute[k])
  // The stream's own request is left out: an EventSource never sees its
  // answer's status (it asks /auth/me, which waits at the gate, and tries
  // again after its backoff).
  const waited: Record<string, number> = {}
  const asked = server.log.filter((e) => e.path !== '/api/v1/events')
  for (const e of asked) {
    if (e.status !== 429) continue
    const answered = e.t + server.latency
    const next = asked.find((x) => x.tab === e.tab && x.t > answered)
    if (next) waited[e.tab] = Math.min(waited[e.tab] ?? Infinity, (next.t - answered) / (e.retry * 1000))
  }
  for (const t of [...tabs, ...(fourth ? [fourth] : [])]) t.close()
  const levels = server.levels.filter((l) => l.t >= start).map((l) => l.level)
  return { perTabPerMinute, refused, byPath, levels, lowest: Math.min(...levels), oldest, opened, settled, waited, tabs: fourth ? [...tabs, fourth] : tabs }
}

/** The environment (the app's types know no Node). */
const env = (globalThis as { process?: { env: Record<string, string | undefined> } }).process?.env ?? {}

function report(name: string, r: Run) {
  if (!env.BURST_REPORT) return
  console.info(`\n${name}\n${JSON.stringify(r, null, 1)}`)
}

beforeEach(() => {
  vi.useFakeTimers({ now: new Date('2026-12-03T10:00:00Z') })
})

afterEach(() => {
  vi.useRealTimers()
})

/** Lists shown only as a count elsewhere: this browser's device row and the Admin count (api/spacing.ts, BACKGROUND). */
const all = (r: Run) => Object.values(r.perTabPerMinute).reduce((a, b) => a + b, 0)
const oldestShown = (r: Run) => Math.max(...Object.entries(r.oldest).flatMap(([tab, keys]) => Object.entries(keys).filter(([k]) => tab !== 'topic' && k !== 'devices').map(([, v]) => v)))

// The bounds. A list on screen whose data changes all the time is fetched
// at most once per interval: 1.2 s after the first change, 2 s later, then
// every 3 s, so at most 21 times a minute; a list seen only as a count
// elsewhere at most every 10, 20, then 30 s, 4 times a minute. Diagnostics
// and Overview show three such lists each and one in the background; the
// topic page none (its messages come by the stream) and three in the
// background: at most 67, 67 and 12 a minute. The bound is 70 a tab (the
// end-to-end proof's is 120, the allowance's refill, per page). The three
// together ask at most 150 a minute, 30 more than the allowance gives back,
// so a burst at ten a second lasts twenty minutes before it runs short, and
// the gate and the slower pace after a 429 take over (the third case). At
// the incident's rate each message is one change (the server's two words on
// it a second apart are one refetch): at most one fetch a message per list
// on screen, 30 a minute for a page of three, 70 for the three tabs, about
// half the refill: it never runs short. The cap (3 s) is also how late the
// last change of a burst can show, and one answer more: well within the 5 s
// the end-to-end proof allows.
describe('a burst of messages, three tabs of one admin', () => {
  it("at the incident's rate: nine a minute for ten minutes", async () => {
    const r = await burst(90, 60_000 / 9)
    report('9 a minute, 10 minutes', r)
    expect(r.refused).toEqual({})
    expect(r.lowest).toBeGreaterThanOrEqual(BURST - 30)
    for (const [tab, n] of Object.entries(r.perTabPerMinute)) expect(n, tab).toBeLessThanOrEqual(30)
    expect(all(r)).toBeLessThanOrEqual(70)
    expect(oldestShown(r)).toBeLessThanOrEqual(SPACING.gather + 200)
    expect(r.opened).not.toBeNull()
    expect(r.opened).toBeLessThanOrEqual(2000)
  }, 120_000)

  it('at ten a second for a minute', async () => {
    const r = await burst(600, 100)
    report('10 a second, 60 s', r)
    expect(r.refused).toEqual({})
    expect(r.lowest).toBeGreaterThanOrEqual(500)
    for (const [tab, n] of Object.entries(r.perTabPerMinute)) expect(n, tab).toBeLessThanOrEqual(70)
    expect(all(r)).toBeLessThanOrEqual(150)
    // What is on screen is at most a few seconds old: the cap and one answer.
    expect(oldestShown(r)).toBeLessThanOrEqual(SPACING.shown.cap + 200)
    expect(r.opened).not.toBeNull()
    expect(r.opened).toBeLessThanOrEqual(2000)
    // Every tab shows the newest message, and its lists catch up, within 5 s of the burst's end.
    for (const [tab] of PAGES) expect(r.settled[tab], tab).toBeLessThanOrEqual(5000)
  }, 120_000)

  it('at ten a second, the allowance used up by someone else of the person', async () => {
    const r = await burst(600, 100, true)
    report('10 a second, 60 s, drained at 30 s', r)
    // No tab asks again before Retry-After; each slows down, so the allowance comes back.
    for (const [tab, w] of Object.entries(r.waited)) expect(w, tab).toBeGreaterThanOrEqual(1)
    expect(r.levels.at(-1)).toBeGreaterThanOrEqual(50)
    // The page opened while it was empty loads, once the allowance gives back what it needs.
    expect(r.opened).not.toBeNull()
    expect(r.opened).toBeLessThanOrEqual(8000)
    // For a minute after a 429 a list is refetched every 15 s at most (the page says so).
    for (const [tab] of PAGES) expect(r.settled[tab], tab).toBeLessThanOrEqual(SPACING.short + 1000)
  }, 120_000)
})

// RC7: a repeat is one more message of a group, applied as it arrives
// (queries.ts ingestMessage): its row takes the newest's place, the counts
// count the group once, and nothing is asked for it. The RC6 bounds above
// hold with grouping on, and 375 repeats cost no request beyond what one
// message costs. On rc.6 the topic showed 375 rows and 375 unread.
describe('a burst of repeats, three tabs of one admin (RC7)', () => {
  it('375 in two minutes: the RC6 bounds hold, one row ×375, one unread', async () => {
    const r = await burst(375, 120_000 / 375, false, true)
    report('375 repeats in 2 minutes', r)
    expect(r.refused).toEqual({})
    for (const [tab, n] of Object.entries(r.perTabPerMinute)) expect(n, tab).toBeLessThanOrEqual(70)
    expect(all(r)).toBeLessThanOrEqual(150)
    expect(oldestShown(r)).toBeLessThanOrEqual(SPACING.shown.cap + 200)
    for (const [tab] of PAGES) expect(r.settled[tab], tab).toBeLessThanOrEqual(5000)
    // The topic's tab, and the one opened mid-burst: one row, the newest, with the count.
    for (const t of r.tabs.filter((x) => x.page === 'topic')) {
      const rows = t.qc.getQueryData<Pages>(['messages', { topic: 'wazuh' }])?.pages.flatMap((p) => p.messages) ?? []
      expect(rows.map((m) => [m.id, m.group?.count]), t.name).toEqual([['m375', 375]])
      expect(t.qc.getQueryData<Topic[]>(['topics'])?.[0].unread, t.name).toBe(1)
    }
  }, 120_000)

  it('at ten a second for a minute, as RC6 measured it', async () => {
    const r = await burst(600, 100, false, true)
    report('600 repeats, 10 a second', r)
    expect(r.refused).toEqual({})
    expect(r.lowest).toBeGreaterThanOrEqual(500)
    for (const [tab, n] of Object.entries(r.perTabPerMinute)) expect(n, tab).toBeLessThanOrEqual(70)
    expect(all(r)).toBeLessThanOrEqual(150)
    for (const [tab] of PAGES) expect(r.settled[tab], tab).toBeLessThanOrEqual(5000)
  }, 120_000)

  /** The requests every tab made in the 30 s after `act` began, with the server's change events off: what the messages themselves cost. */
  async function cost(act: (server: BurstServer) => Promise<void>, before = 0): Promise<Record<string, number>> {
    const server = new BurstServer(100, false)
    for (let i = 0; i < before; i++) server.publish(`file ${i} changed`, REPEAT)
    const tabs: Tab[] = []
    for (const [name, page] of PAGES) tabs.push(await openTab(server, name, page, await tabModules(() => vi.resetModules())))
    await vi.advanceTimersByTimeAsync(10_000)
    const from = server.log.length
    await act(server)
    await vi.advanceTimersByTimeAsync(30_000)
    for (const t of tabs) t.close()
    const out: Record<string, number> = Object.fromEntries(PAGES.map(([name]) => [name, 0]))
    for (const e of server.log.slice(from)) out[e.tab] += 1
    return out
  }

  it('375 repeats cost no request beyond what one message costs', async () => {
    const one = await cost(async (server) => server.publish('the only one', 'Disk 3: reallocated sectors rising'))
    const many = await cost(async (server) => {
      for (let i = 0; i < 375; i++) {
        server.publish(`file ${i} changed`, REPEAT)
        await vi.advanceTimersByTimeAsync(320)
      }
    })
    report('requests: one message, 375 repeats', { one, many } as never)
    expect(many).toEqual(one)
    expect(Object.values(one).every((n) => n === 0)).toBe(true)
  }, 120_000)

  it('nor when the group began before the tabs were opened', async () => {
    const one = await cost(async (server) => server.publish('the only one', 'Disk 3: reallocated sectors rising'), 10)
    const many = await cost(async (server) => {
      for (let i = 10; i < 375; i++) {
        server.publish(`file ${i} changed`, REPEAT)
        await vi.advanceTimersByTimeAsync(320)
      }
    }, 10)
    expect(many).toEqual(one)
  }, 120_000)
})
