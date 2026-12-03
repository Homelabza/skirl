// SPDX-License-Identifier: AGPL-3.0-only

// docs/specs/RC6.md, section 2, item 5, the slow run: the incident's own
// rate, nine messages a minute for ten minutes, in real time (the
// server's rate limiter and change events and the browsers' timers
// cannot be moved together: e2e/burst.ts says why). As the fast run
// (e2e/burst.spec.ts), and after every message each open page shows it
// within 5 s; the person's allowance, worked out from the counts every
// 10 s, never drains. Its own project and CI job, so the main e2e job
// does not grow by ten minutes. The numbers go to
// e2e-results/burst-burst-slow.json.

import { findings, openPages, opens, PAGES, PERSON, report, send, shown, startRun } from './burst.ts'
import { expect, test } from './helpers.ts'

const PORT = Number(process.env.SKIRL_E2E_BURST_PORT ?? 18611)
const PUSH_PORT = Number(process.env.SKIRL_E2E_PUSH_PORT ?? 18491)
const EVERY_MS = 60_000 / 9
const COUNT = 90
/** Every this many messages the fourth context opens the topic. */
const OPEN_EVERY = 10
/**
 * Requests a minute one open page may make while messages keep coming at
 * this rate: 40, a third of what the app's reads allowance gives back in a
 * minute (120), since the three open pages share it, as every tab of a
 * person does. Above it, the allowance drains however slowly; on rc6 with
 * the server's side only the pages made 66 to 128 and emptied it in four
 * minutes.
 */
const BOUND = 40
/**
 * The allowance never drains: the lowest level of each of the person's
 * two (the app's reads, judged for the pages; the other, for the sender)
 * stays at or above FLOOR, and the reads' level at the end is within
 * SETTLED of where it was two minutes in (it is not still falling).
 */
const FLOOR = PERSON.burst / 2
const SETTLED = 60

test.setTimeout(900_000)

test('nine messages a minute for ten minutes: the allowance never drains', async ({ browser }) => {
  const run = await startRun(PORT, 'burst-slow', PUSH_PORT)
  try {
    const { pages, opener } = await openPages(browser, run)
    const failed: string[] = []
    const start = run.rec.now()
    const late: { i: number; page: string; ms: number | null }[] = []
    const openings: { i: number; ms: number | null }[] = []
    const shownMs: number[] = []
    let messages = 1
    let refusedSends = 0
    for (let i = 1; i <= COUNT; i++) {
      await new Promise((r) => setTimeout(r, Math.max(0, start + (i - 1) * EVERY_MS - run.rec.now())))
      const s = await send(run, i)
      if (s.status !== 200) {
        refusedSends++
        continue
      }
      messages++
      const n = messages
      const seen = await Promise.all(pages.map(async (c) => ({ i, page: c.name, ms: await shown(c.name as (typeof PAGES)[number], c.page, i, n, 5000) })))
      for (const x of seen) if (x.ms === null) late.push(x)
      else shownMs.push(x.ms)
      if (i % OPEN_EVERY === 5) openings.push({ i, ms: await opens(opener.page, i, 2000) })
    }
    await new Promise((r) => setTimeout(r, 10_000))
    for (const o of openings) if (o.ms === null) failed.push(`the fourth context did not show the topic's newest message within 2 s (message ${o.i})`)
    if (late.length > 0) failed.push(`${late.length} times a page did not show the newest message within 5 s: ${JSON.stringify(late.slice(0, 10))}`)
    await expect.poll(() => run.receipts.posted, { timeout: 10_000 }).toBeGreaterThanOrEqual(messages * 4)
    const f = await findings(run, 'burst-slow', [...pages, opener], start, run.rec.now(), BOUND, 10_000)
    const lowest = f.numbers.lowest as { reads: number; other: number }
    if (lowest.reads < FLOOR) failed.push(`the app's reads allowance fell to ${lowest.reads} of ${PERSON.burst}`)
    if (lowest.other < FLOOR) failed.push(`the person's other allowance (the sends) fell to ${lowest.other} of ${PERSON.burst}`)
    const reads = (f.numbers.allowance as { s: number; reads: number }[]).filter((l) => l.s >= 120 && l.s <= (COUNT * EVERY_MS) / 1000)
    const [first, last] = [reads[0]?.reads ?? 0, reads.at(-1)?.reads ?? 0]
    if (last < first - SETTLED) failed.push(`the app's reads allowance was still falling: ${first} two minutes in, ${last} at the end`)
    const slowest = Math.max(0, ...shownMs)
    report('burst-slow', { messages, refusedSends, openings, late: late.length, slowestShownMs: slowest, ...f.numbers })
    expect([...failed, ...f.failed]).toEqual([])
  } finally {
    await run.stop()
  }
})
