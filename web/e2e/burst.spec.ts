// SPDX-License-Identifier: AGPL-3.0-only

// docs/specs/RC6.md, section 2, item 5, the fast run: a burst of messages
// cannot make the app refuse its own person. On 2026-12-03 nine alerts a
// minute to one topic with four devices made the owner's own tabs use up
// his request allowance; the pages he was waiting for were refused with
// the rest. Here: ten a second for 60 s, sent with the person's own token
// (on 1.0.0-rc.5 the sends and the app share one allowance: the hard
// case), while three of the person's pages are open (the topic, Admin →
// Diagnostics, Admin → Overview) and four devices confirm every push.
// Throughout and afterwards: no 429 for the person in the server's log; a
// fourth context opens the topic with its newest message within 2 s; each
// open page shows the newest message within 5 s of the burst's end; each
// page stays under BOUND requests a minute; every receipt is taken. The
// numbers go to e2e-results/burst-burst.json. A Skirl of its own, with
// the real rate limits (e2e/burst.ts).

import { findings, openPages, opens, PAGES, report, send, shown, startRun } from './burst.ts'
import { expect, test } from './helpers.ts'

const PORT = Number(process.env.SKIRL_E2E_BURST_PORT ?? 18610)
const PUSH_PORT = Number(process.env.SKIRL_E2E_PUSH_PORT ?? 18491)
const EVERY_MS = 100
const COUNT = 600
/** When (ms into the burst) the fourth context opens the topic; and once after. */
const OPEN_AT = [10_000, 25_000, 40_000, 55_000]
/**
 * Requests a minute one open page may make (the native API and the ntfy
 * routes; the app's own files are not limited) during the burst: 120,
 * what the person's allowance gives back in a minute (one every 500 ms),
 * so no one page can empty it by itself however long a burst lasts; over
 * this minute the three use at most half of the 720 the app's reads
 * allowance has (600 at once and 120 back), the rest left for the
 * person's other tabs. It is also what "at most a few seconds old" needs:
 * a list on screen refetched at most every 2 s is 30 a minute, and these
 * pages show at most four lists that change with every message. On
 * 1.0.0-rc.5 they made 430 to 613; the slow run holds them to 40.
 */
const BOUND = 120

test.setTimeout(300_000)

test('ten messages a second for a minute: the app never refuses its own person', async ({ browser }) => {
  const run = await startRun(PORT, 'burst', PUSH_PORT)
  try {
    const { pages, opener } = await openPages(browser, run)
    const failed: string[] = []
    let acked = 0
    const start = run.rec.now()
    const at = (ms: number) => new Promise((r) => setTimeout(r, Math.max(0, start + ms - run.rec.now())))
    const sender = (async () => {
      const sends: Promise<{ status: number }>[] = []
      for (let i = 1; i <= COUNT; i++) {
        await at((i - 1) * EVERY_MS)
        sends.push(send(run, i).then((s) => ((acked = s.status === 200 ? Math.max(acked, i) : acked), s)))
      }
      return Promise.all(sends)
    })()
    const openings: { s: number; ms: number | null }[] = []
    for (const ms of OPEN_AT) {
      await at(ms)
      openings.push({ s: ms / 1000, ms: await opens(opener.page, acked, 2000) })
    }
    const sent = await sender
    const end = run.rec.now()
    const accepted = sent.filter((s) => s.status === 200).length
    const messages = 1 + accepted
    // Each open page shows the newest message within 5 s of the last send's answer.
    const showing = await Promise.all(pages.map(async (c) => ({ page: c.name, ms: await shown(c.name as (typeof PAGES)[number], c.page, acked, messages, 5000) })))
    openings.push({ s: Math.round((run.rec.now() - start) / 1000), ms: await opens(opener.page, acked, 2000) })
    // Afterwards: the pages settle.
    await new Promise((r) => setTimeout(r, 10_000))
    for (const o of openings) if (o.ms === null || o.ms > 2000) failed.push(`the fourth context did not show the topic's newest message within 2 s (at ${o.s} s)`)
    for (const s of showing) if (s.ms === null) failed.push(`${s.page} did not show the newest message within 5 s of the burst's end`)
    await expect.poll(() => run.receipts.posted, { timeout: 10_000 }).toBeGreaterThanOrEqual(messages * 4)
    const f = await findings(run, 'burst', [...pages, opener], start, run.rec.now(), BOUND, 5000)
    const refusedSends = sent.length - accepted
    report('burst', { messages, burstSeconds: Math.round((end - start) / 1000), refusedSends, openings, showing, ...f.numbers })
    expect([...failed, ...f.failed]).toEqual([])
  } finally {
    await run.stop()
  }
})
