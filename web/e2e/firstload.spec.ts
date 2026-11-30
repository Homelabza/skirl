// SPDX-License-Identifier: AGPL-3.0-only

// A cold first visit to /login, /inbox, /admin/overview and /help behind a
// proxy that does not compress (docs/specs/T1a.md, section 1): requests,
// bytes on the wire and bytes once decoded, written to
// e2e-results/firstload.json. The first load of /inbox may not grow more
// than 10% over the figure measured when compression went in, and no first
// visit loads the licences (RC1, 1.2).

import { writeFileSync } from 'node:fs'
import { type Browser, type Page, request as apiRequest } from '@playwright/test'
import { DIRECT, ORIGIN, type Seen, startProxy, startSkirl, totals } from './firstload.ts'
import { expect, test } from './helpers.ts'
import { SETUP_HEADERS } from './setupToken.ts'

/**
 * Bytes on the wire for a cold visit to /inbox, measured on 2026-11-26
 * with the build that brought in compression (the report in the T1a pull
 * request). Raise it only on purpose.
 *
 * Raised on purpose by SEC2 (2026-11-29). Its fixes, together, added
 * 8,907 bytes to a cold /inbox (341,352 on 1.0.0-test.11, 350,259 with
 * all of SEC2, measured the same way): the lock after inactivity, which
 * every signed-in page runs, and the report of use when the app opens
 * (4,185 of them; splitting them into chunks of their own cost more than it
 * saved, five more responses), the question before an action button sends
 * anything and the device's allow list, the search that says it was cut
 * short, and who may delete a message. The figure grows by 8,907 / 1.1, so
 * the margin left is what it was before SEC2.
 *
 * Raised on purpose by SEC3 (builder R, 2026-11-29): the headers every
 * answer now carries (XSS4, XSS6) added 5,026 bytes to a cold /inbox,
 * about 140 on each of its 36 answers: Cross-Origin-Resource-Policy and
 * Cross-Origin-Opener-Policy, and script-src and object-src in the policy
 * (350,315 with the 1.0.0-test.12 server and the same web app, 355,341
 * with this one). The Permissions-Policy goes with pages only, so it costs
 * one answer's worth. The figure grows by 5,026 / 1.1.
 */
const INBOX_WIRE_BYTES = 311_580 + 8_097 + 4_569

const user = { username: 'firstload', password: 'firstload-not-a-real-password' }

let skirl: { stop: () => void }
let proxy: Awaited<ReturnType<typeof startProxy>>
let state: Awaited<ReturnType<Awaited<ReturnType<typeof apiRequest.newContext>>['storageState']>>

test.describe.configure({ mode: 'serial' })

test.beforeAll(async () => {
  skirl = await startSkirl()
  proxy = await startProxy()
  const api = await apiRequest.newContext({ baseURL: ORIGIN })
  expect((await api.post('/api/v1/setup/admin', { data: { ...user, display_name: 'First Load' }, headers: SETUP_HEADERS })).status()).toBe(201)
  const tok = await api.post('/api/v1/tokens', { data: { name: 'seed', topic: '', can_read: false, can_publish: true } })
  const { token } = (await tok.json()) as { token: string }
  // The same twelve messages every time, in three topics.
  for (let i = 0; i < 12; i++) {
    const topic = ['backups', 'alerts', 'deploys'][i % 3]
    const res = await fetch(`${DIRECT}/${topic}`, {
      method: 'POST',
      headers: { Authorization: `Bearer ${token}`, Title: `Message ${i + 1} in ${topic}`, Priority: String((i % 5) + 1) },
      body: `pve-01 → offsite. ${i + 1} of 12: 14 VMs, no errors, 212 GB written in 41 minutes.`,
    })
    expect(res.status).toBe(200)
  }
  state = await api.storageState()
  await api.dispose()
})

test.afterAll(async () => {
  await proxy?.close()
  skirl?.stop()
})

/** A cold visit: a new context (empty cache, no service worker). */
async function visit(browser: Browser, path: string, signedIn: boolean, ready: (p: Page) => Promise<void>): Promise<Seen[]> {
  const context = await browser.newContext({ baseURL: ORIGIN, storageState: signedIn ? state : undefined })
  proxy.reset()
  const page = await context.newPage()
  await page.goto(path)
  await ready(page)
  // What follows the first screen: the service worker, fonts, the stream.
  await page.waitForTimeout(2500)
  const seen = proxy.seen()
  await context.close()
  return seen
}

test('a cold first visit, measured through a proxy that does not compress', async ({ browser }) => {
  const pages: Record<string, Seen[]> = {
    '/login': await visit(browser, '/login', false, (p) => expect(p.getByRole('button', { name: 'Sign in' })).toBeVisible()),
    '/inbox': await visit(browser, '/inbox', true, (p) => expect(p.getByRole('heading', { name: 'Message 12 in deploys' })).toBeVisible()),
    '/admin/overview': await visit(browser, '/admin/overview', true, (p) =>
      expect(p.getByRole('heading', { name: 'Overview', exact: true })).toBeVisible(),
    ),
    // Help's footer links to the licences (RC1, 1.2): they load when opened, never before.
    '/help': await visit(browser, '/help', true, (p) => expect(p.locator('footer.help-foot').getByRole('link', { name: 'Licences' })).toBeVisible()),
  }
  for (const [path, seen] of Object.entries(pages)) {
    expect(seen.filter((s) => s.path.startsWith('/licences/')).map((s) => s.path), `${path}: the licences loaded on a first visit`).toEqual([])
  }
  const report = Object.fromEntries(Object.entries(pages).map(([path, seen]) => [path, { ...totals(seen), seen }]))
  writeFileSync('e2e-results/firstload.json', JSON.stringify(report, null, 2))
  const table = Object.entries(report)
    .map(([path, t]) => `${path}: ${t.requests} requests, ${t.wire} bytes on the wire, ${t.body} bytes decoded`)
    .join('\n')
  console.log(table)
  await test.info().attach('first load', { body: table, contentType: 'text/plain' })
  expect(report['/inbox'].wire, `bytes on the wire for a cold /inbox (${INBOX_WIRE_BYTES} when compression went in)`).toBeLessThanOrEqual(
    Math.round(INBOX_WIRE_BYTES * 1.1),
  )
})
