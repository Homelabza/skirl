// SPDX-License-Identifier: AGPL-3.0-only

// What a step's command prints (CodeBox's "It prints", src/components/
// CodeBox.tsx), as e2e/helpChecks.ts holds Help's: it wraps at spaces only,
// each word whole, and a word longer than the box scrolls in it, from the
// keyboard too. On a phone it broke inside words. Every sender whose steps
// show one is opened in Connect and on a topic's Send tab, before and after
// New token (the steps that hold the token, and what they print, show only
// with a secret); and Connect's health check, two minutes after "It is set
// up", when it shows.

import { expect, type Page } from '@playwright/test'
import { SENDERS } from '../src/topic/senders.ts'
import { hasSecret, NO_TOKEN, type Rendered, SNIPPETS, type SnippetParams, withoutPlaceholder } from '../src/topic/snippets.ts'
import { WEBHOOKS } from '../src/topic/webhookSnippets.ts'

/**
 * In the page: every "It prints" box of a step (.code-prints pre) that has
 * a word over two lines, or that scrolls sideways without being reached
 * from the keyboard; and how many boxes there were.
 */
export function printsProblems(): { problems: string[]; boxes: number } {
  const problems: string[] = []
  let boxes = 0
  // The boxes of a range on more than one line: two that share no height.
  const lines = (r: Range) => {
    const rects = [...r.getClientRects()].filter((b) => b.width > 0 && b.height > 0)
    const out: DOMRect[] = []
    for (const b of rects) if (!out.some((o) => b.top < o.bottom - 2 && o.top < b.bottom - 2)) out.push(b)
    return out.length
  }
  for (const box of document.querySelectorAll<HTMLElement>('.code-prints pre')) {
    const r = box.getBoundingClientRect()
    if (r.width === 0 && r.height === 0) continue
    boxes++
    const command = box.closest('.code-prints')?.previousElementSibling?.querySelector('pre')?.textContent?.split('\n')[0].slice(0, 40)
    const where = `what "${command}" prints`
    const walk = document.createTreeWalker(box, NodeFilter.SHOW_TEXT)
    for (let n = walk.nextNode(); n; n = walk.nextNode()) {
      for (const m of (n.textContent ?? '').matchAll(/\S+/g)) {
        const range = document.createRange()
        range.setStart(n, m.index)
        range.setEnd(n, m.index + m[0].length)
        const k = lines(range)
        if (k > 1) problems.push(`"${m[0].slice(0, 40)}" is broken over ${k} lines in ${where}`)
      }
    }
    const over = box.scrollWidth - box.clientWidth
    if (over <= 1) continue
    const x = getComputedStyle(box).overflowX
    if (x !== 'auto' && x !== 'scroll') problems.push(`${where} is ${over} px wider than its box, which does not scroll`)
    if (box.tabIndex !== 0) problems.push(`${where} scrolls in a box the keyboard does not reach (tabindex ${box.getAttribute('tabindex')})`)
  }
  return { problems, boxes }
}

/** The "It prints" boxes of a sender's steps: with no token yet (those that hold one are left out), and with a secret. */
function printsOf(id: string): { none: number; secret: number } {
  const count = (r: Rendered) => (r.kind === 'steps' ? r.steps.filter((s) => s.prints).length : 0)
  const render = (token: string): Rendered => {
    const p: SnippetParams = { server: 'https://notify.example.com', topic: 'alerts-uptime', token, username: 'layout' }
    const hook = WEBHOOKS.find((w) => w.id === id)
    const r = hook ? hook.render({ ...p, events: '' }) : (SNIPPETS.find((s) => s.id === id)?.render(p) ?? { kind: 'steps', steps: [] })
    return hasSecret(token) ? r : withoutPlaceholder(r)
  }
  return { none: count(render(NO_TOKEN)), secret: count(render(`tk_${'x'.repeat(29)}`)) }
}

/**
 * Opens, for every sender that has one, the steps that show what a command
 * prints (open: goes to a path and waits until it has drawn), and measures
 * each box; then Connect's health check. New token is answered in the page,
 * so no token is made on the server for the routes visited later.
 */
export async function printsBoxProblems(page: Page, open: (page: Page, path: string) => Promise<void>): Promise<string[]> {
  const found: string[] = []
  const measure = async (where: string, want: number) => {
    await expect(page.locator('.code-prints pre'), `${where}: its "It prints" boxes`).toHaveCount(want)
    const got = await page.evaluate(printsProblems)
    if (got.boxes !== want) found.push(`${where}: ${got.boxes} "It prints" boxes measured, of ${want}`)
    found.push(...got.problems.map((p) => `${where}: ${p}`))
  }
  const senders = SENDERS.map((s) => ({ id: s.id, ...printsOf(s.id) })).filter((s) => s.secret > 0)
  // Wazuh's three checks and the Docker companion's at least: a sender found with none would leave this checking nothing.
  expect(senders.map((s) => s.id), 'the senders whose steps show what a command prints').toEqual(expect.arrayContaining(['wazuh', 'docker']))
  await page.route('**/api/v1/tokens', async (route) => {
    if (route.request().method() !== 'POST') return route.fallback()
    const asked = route.request().postDataJSON() as { name: string; topic: string }
    const now = Math.floor(Date.now() / 1000)
    await route.fulfill({
      status: 201,
      json: { id: 990_001, user: 'layout', name: asked.name, prefix: 'tk_••••••••page', topic: asked.topic, can_read: false, can_publish: true, created_at: now, made_by: 'session', token: `tk_${'p'.repeat(29)}` },
    })
  })
  for (const s of senders) {
    for (const path of [`/connect?sender=${s.id}&topic=alerts-uptime`, `/topics/alerts-uptime?tab=send&sender=${s.id}`]) {
      await open(page, path)
      await measure(path, s.none)
      await page.getByRole('button', { name: 'New token', exact: true }).click()
      await measure(`${path}, New token pressed`, s.secret)
    }
  }
  await page.unroute('**/api/v1/tokens')
  // Connect's health check: shown when nothing has arrived two minutes (WAIT_MS, routes/Connect.tsx) after "It is set up".
  const late = await page.context().newPage()
  await late.clock.install()
  await open(late, '/connect?sender=curl&topic=backups')
  await late.getByRole('button', { name: 'It is set up: wait for its first message' }).click()
  await late.clock.fastForward(120_000)
  await expect(late.getByText('Nothing yet after two minutes.', { exact: false })).toBeVisible()
  const health = await late.evaluate(printsProblems)
  if (health.boxes !== 1) found.push(`Connect, two minutes on: ${health.boxes} "It prints" boxes measured, of 1 (the health check's)`)
  found.push(...health.problems.map((p) => `Connect, two minutes on: ${p}`))
  await late.close()
  return found
}
