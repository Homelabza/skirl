// SPDX-License-Identifier: AGPL-3.0-only

// SEC3, AUTHZ4: a tab's live connection (/api/v1/events) ends at once when
// the access it relies on is taken away, by the app or by the skirl
// commands beside the server. What the person sees then, and that the tab
// does not keep knocking: it connects again once when it lost a topic,
// and not at all once it is signed out or locked. A Skirl of its own
// (e2e/firstload.ts), whose session clock the test moves (SKIRL_E2E_CLOCK,
// as sessions.spec.ts does).

import { execFileSync } from 'node:child_process'
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { type APIRequestContext, type Browser, type Page, request as apiRequest } from '@playwright/test'
import { startSkirl } from './firstload.ts'
import { expect, test, watch } from './helpers.ts'
import { SETUP_HEADERS } from './setupToken.ts'

const PORT = Number(process.env.SKIRL_E2E_STREAMS_PORT ?? 21550)
const ORIGIN = `http://127.0.0.1:${PORT}`
const ADMIN = { username: 'keeper', password: 'keeper-not-a-real-password' }
const AT_ONCE = { timeout: 3000 }

let skirl: { stop: () => void; dir: string }
let clockDir: string
let clockFile: string
let admin: APIRequestContext

test.describe.configure({ mode: 'serial' })
test.use({ baseURL: ORIGIN })

test.beforeAll(async () => {
  clockDir = mkdtempSync(join(tmpdir(), 'skirl-e2e-streams-clock-'))
  clockFile = join(clockDir, 'offset')
  writeFileSync(clockFile, '0')
  const before = process.env.SKIRL_E2E_CLOCK
  process.env.SKIRL_E2E_CLOCK = clockFile
  try {
    skirl = await startSkirl(PORT, 'streams')
  } finally {
    if (before === undefined) delete process.env.SKIRL_E2E_CLOCK
    else process.env.SKIRL_E2E_CLOCK = before
  }
  admin = await apiRequest.newContext({ baseURL: ORIGIN })
  expect((await admin.post('/api/v1/setup/admin', { data: { ...ADMIN, display_name: 'Keeper' }, headers: SETUP_HEADERS })).status()).toBe(201)
  for (const name of ['streams-a', 'streams-b']) {
    expect((await admin.post('/api/v1/topics', { data: { name } })).status()).toBe(201)
  }
})

test.afterAll(async () => {
  await admin?.dispose()
  skirl?.stop()
  rmSync(clockDir, { recursive: true, force: true })
})

/** A member who may read both topics, signed in on /topics, its live connection open; n counts its connections. */
async function member(browser: Browser, name: string) {
  const user = { username: name, password: `${name}-not-a-real-password` }
  expect((await admin.post('/api/v1/users', { data: { ...user, role: 'member' } })).status()).toBe(201)
  for (const topic of ['streams-a', 'streams-b']) {
    expect((await admin.put(`/api/v1/topics/${topic}/access/${name}`, { data: { can_read: true, can_publish: false } })).status()).toBeLessThan(300)
  }
  const ctx = await browser.newContext({ baseURL: ORIGIN })
  const problems = await watch(ctx)
  const page = await ctx.newPage()
  const seen = { n: 0 }
  page.on('request', (r) => {
    if (new URL(r.url()).pathname === '/api/v1/events') seen.n++
  })
  await page.goto('/login')
  await page.getByLabel('Username', { exact: true }).fill(user.username)
  await page.getByLabel('Password', { exact: true }).fill(user.password)
  const stream = page.waitForResponse((r) => new URL(r.url()).pathname === '/api/v1/events')
  await page.getByRole('button', { name: 'Sign in' }).click()
  await expect(page).toHaveURL(/\/inbox/)
  await stream
  await page.goto('/topics')
  await expect(topicLink(page, 'streams-a')).toBeVisible()
  await expect(topicLink(page, 'streams-b')).toBeVisible()
  await expect.poll(() => seen.n).toBeGreaterThan(0)
  return { ctx, page, problems, seen }
}

const topicLink = (p: Page, name: string) => p.getByRole('main').getByRole('link', { name: new RegExp(name) })

/** How many more connections the tab makes in the next ms. */
async function connectionsIn(page: Page, seen: { n: number }, ms: number) {
  const from = seen.n
  await page.waitForTimeout(ms)
  return seen.n - from
}

test('a topic taken away: the tab drops it at once and connects again once', async ({ browser }) => {
  const m = await member(browser, 'pia')
  const from = m.seen.n
  expect((await admin.delete('/api/v1/topics/streams-a/access/pia')).status()).toBe(204)
  await expect(topicLink(m.page, 'streams-a')).toHaveCount(0, AT_ONCE)
  await expect(topicLink(m.page, 'streams-b')).toBeVisible()
  await m.page.waitForTimeout(3000)
  // One new connection, without streams-a (two at most, if the change and
  // the server's check of the stream each said so).
  expect(m.seen.n - from).toBeGreaterThanOrEqual(1)
  expect(m.seen.n - from).toBeLessThanOrEqual(2)
  expect(await connectionsIn(m.page, m.seen, 5000)).toBe(0)
  expect(m.problems).toEqual([])
  await m.ctx.close()
})

test('a person disabled with skirl user disable: the tab goes to sign-in at once and stops connecting', async ({ browser }) => {
  const m = await member(browser, 'dex')
  const bin = resolve(process.env.SKIRL_BIN ?? '../skirl-e2e')
  // Beside the running server, as on the owner's machine.
  execFileSync(bin, ['user', 'disable', 'dex', '--data-dir', skirl.dir], { stdio: 'pipe' })
  await expect(m.page).toHaveURL(/\/login/, AT_ONCE)
  await expect(m.page.getByRole('button', { name: 'Sign in' })).toBeVisible()
  expect(await connectionsIn(m.page, m.seen, 10_000)).toBeLessThanOrEqual(1)
  expect(m.problems).toEqual([])
  await m.ctx.close()
})

test('Lock after made shorter: a tab unused for longer locks at once and stops connecting', async ({ browser }) => {
  const m = await member(browser, 'lou')
  // Twenty minutes without use, on the server's clock (Lock after: Never).
  writeFileSync(clockFile, String(20 * 60))
  await m.page.waitForTimeout(250) // the server reads the file at most every 100 ms
  // The admin's own sign-in is as old: set it before anything else.
  expect((await admin.patch('/api/v1/admin/settings', { data: { sign_in: { lock_after: 900 } } })).status()).toBe(200)
  await expect(m.page).toHaveURL(/\/login/, AT_ONCE)
  // The lock screen asks only for the password.
  await expect(m.page.getByLabel('Username', { exact: true })).toHaveCount(0)
  await expect(m.page.getByLabel('Password', { exact: true })).toBeVisible()
  expect(await connectionsIn(m.page, m.seen, 10_000)).toBeLessThanOrEqual(1)
  expect(m.problems).toEqual([])
  await m.ctx.close()
})
