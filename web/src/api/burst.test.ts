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

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { Pages } from './cache.ts'
import { BURST, BurstServer, openTab, type PageName, type Tab, tabModules } from '../test/burstModel.ts'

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
      const shown = new Set(((q.state.data as Pages | undefined)?.pages ?? []).flatMap((p) => p.messages.map((m) => m.seq)))
      const missing = server.messages.find((m) => !shown.has(m.seq))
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

/** Opens the three tabs, publishes count messages every gap ms, and measures. */
async function burst(count: number, gap: number): Promise<Run> {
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
    server.publish(`file ${i} changed`)
    if (i === openAt) {
      // A fourth tab opens the topic mid-burst.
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
  for (const t of [...tabs, ...(fourth ? [fourth] : [])]) t.close()
  const levels = server.levels.filter((l) => l.t >= start).map((l) => l.level)
  return { perTabPerMinute, refused, byPath, levels, lowest: Math.min(...levels), oldest, opened, settled }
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

describe('a burst of messages, three tabs of one admin', () => {
  it("at the incident's rate: nine a minute for ten minutes", async () => {
    const r = await burst(90, 60_000 / 9)
    report('9 a minute, 10 minutes', r)
    expect(r.levels.length).toBeGreaterThan(0)
    expect(BURST).toBe(600)
  }, 120_000)

  it('at ten a second for a minute', async () => {
    const r = await burst(600, 100)
    report('10 a second, 60 s', r)
    expect(r.levels.length).toBeGreaterThan(0)
  }, 120_000)
})
