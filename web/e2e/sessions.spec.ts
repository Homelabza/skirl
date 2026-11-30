// SPDX-License-Identifier: AGPL-3.0-only

// SEC2, lock after inactivity (docs/specs/SEC2.md), in a browser against a
// Skirl of its own: a warning a minute before, "Stay signed in", two tabs
// that lock and come back together, the sign-in screen that asks only for
// the password and returns to the page (or to the message a notification
// opened), sign-out in one tab ending the others, a shared computer's
// sign-in, and the installed app that stays signed in.
//
// Nobody waits 15 minutes: the browser's clock is Playwright's
// (context.clock), and the server's is moved with SKIRL_E2E_CLOCK, a file
// holding seconds that ./skirl-e2e adds to the time sessions are judged by
// (internal/server/clock_e2e.go; release builds have no such thing).

import { mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { type Browser, type BrowserContext, type Page, request as apiRequest } from '@playwright/test'
import { startSkirl } from './firstload.ts'
import { expect, test, watch } from './helpers.ts'
import { SETUP_HEADERS } from './setupToken.ts'

const PORT = Number(process.env.SKIRL_E2E_SESSIONS_PORT ?? 20520)
const ORIGIN = `http://127.0.0.1:${PORT}`
const ADMIN = { username: 'locker', password: 'locker-not-a-real-password' }
const ANN = { username: 'ann', password: 'ann-not-a-real-password' }
const TOPIC = 'locks'
const MIN = 60_000

let skirl: { stop: () => void }
let clockDir: string
let clockFile: string
let offset = 0
let messageID = ''

test.describe.configure({ mode: 'serial' })
test.use({ baseURL: ORIGIN })

/** Moves the server's clock and every given context's by ms. */
async function pass(ms: number, ...contexts: BrowserContext[]) {
  offset += Math.round(ms / 1000)
  writeFileSync(clockFile, String(offset))
  await new Promise((r) => setTimeout(r, 250)) // the server reads the file at most every 100 ms
  for (const c of contexts) await c.clock.fastForward(ms)
}

async function signIn(page: Page, user = ANN, shared = false) {
  await page.goto('/login')
  await page.getByLabel('Username', { exact: true }).fill(user.username)
  await page.getByLabel('Password', { exact: true }).fill(user.password)
  if (shared) await page.getByRole('checkbox', { name: /This is a shared computer/ }).check()
  await page.getByRole('button', { name: 'Sign in' }).click()
  await expect(page).toHaveURL(/\/inbox/)
}

async function fresh(browser: Browser, init?: () => void, clock = true) {
  const ctx = await browser.newContext({ baseURL: ORIGIN })
  const problems = await watch(ctx)
  if (init) await ctx.addInitScript(init)
  if (clock) await ctx.clock.install()
  return { ctx, problems }
}

test.beforeAll(async () => {
  clockDir = mkdtempSync(join(tmpdir(), 'skirl-e2e-clock-'))
  clockFile = join(clockDir, 'offset')
  writeFileSync(clockFile, '0')
  const before = process.env.SKIRL_E2E_CLOCK
  process.env.SKIRL_E2E_CLOCK = clockFile
  try {
    skirl = await startSkirl(PORT, 'sessions')
  } finally {
    if (before === undefined) delete process.env.SKIRL_E2E_CLOCK
    else process.env.SKIRL_E2E_CLOCK = before
  }
  const api = await apiRequest.newContext({ baseURL: ORIGIN })
  expect((await api.post('/api/v1/setup/admin', { data: { ...ADMIN, display_name: 'Locker' }, headers: SETUP_HEADERS })).status()).toBe(201)
  expect((await api.post('/api/v1/users', { data: { ...ANN, display_name: 'Ann', role: 'member' } })).status()).toBe(201)
  expect((await api.post('/api/v1/topics', { data: { name: TOPIC } })).status()).toBe(201)
  expect((await api.put(`/api/v1/topics/${TOPIC}/access/${ANN.username}`, { data: { can_read: true, can_publish: false } })).status()).toBeLessThan(300)
  // Admin → Settings → Sign-in: lock after 15 minutes.
  expect((await api.patch('/api/v1/admin/settings', { data: { sign_in: { lock_after: 900 } } })).status()).toBe(200)
  const sent = await api.post('/api/v1/messages', { data: { topic: TOPIC, title: 'Disk full on nas01', message: 'at 97%' } })
  expect(sent.status()).toBe(200)
  messageID = ((await sent.json()) as { id: string }).id
  await api.dispose()
})

test.afterAll(() => {
  skirl?.stop()
  rmSync(clockDir, { recursive: true, force: true })
})

test('two tabs: a warning first, Stay signed in, then both lock and come back together', async ({ browser }) => {
  const { ctx, problems } = await fresh(browser)
  const one = await ctx.newPage()
  await signIn(one)
  const two = await ctx.newPage()
  await two.goto('/settings')
  await expect(two.getByRole('heading', { name: 'Settings', level: 1 })).toBeVisible()

  // 14 minutes without use, though both tabs are open and keep themselves
  // up to date: the warning, in both.
  await pass(14 * MIN + 5_000, ctx)
  for (const p of [one, two]) await expect(p.getByText('Skirl locks in a minute without use.')).toBeVisible()
  await two.getByRole('button', { name: 'Stay signed in' }).click()
  for (const p of [one, two]) await expect(p.getByText('Skirl locks in a minute without use.')).toBeHidden()

  // Another 15 minutes without use: both lock. The server refuses the session.
  await pass(15 * MIN + 5_000, ctx)
  for (const p of [one, two]) {
    await expect(p.getByRole('heading', { name: 'Locked.' })).toBeVisible()
    await expect(p.getByText('Signed in as')).toContainText('Ann')
  }
  const me = await one.request.get('/api/v1/auth/me')
  expect(me.status()).toBe(401)
  expect(((await me.json()) as { code: number }).code).toBe(40140)

  // The password in one: both are back where they were.
  await one.getByLabel('Password', { exact: true }).fill(ANN.password)
  await one.getByRole('button', { name: 'Unlock' }).click()
  await expect(one).toHaveURL(/\/inbox/)
  await expect(one.getByRole('heading', { name: 'Disk full on nas01' })).toBeVisible()
  await expect(two).toHaveURL(/\/settings$/)
  await expect(two.getByRole('heading', { name: 'Settings', level: 1 })).toBeVisible()
  expect(problems).toEqual([])
  await ctx.close()
})

test('a notification tapped while locked opens the sign-in screen, then its message', async ({ browser }) => {
  const { ctx, problems } = await fresh(browser)
  const page = await ctx.newPage()
  await signIn(page)
  await pass(15 * MIN + 5_000, ctx)
  await expect(page.getByRole('heading', { name: 'Locked.' })).toBeVisible()
  // What the service worker opens for a tapped notification (sw/click.ts).
  await page.goto(`/m/${messageID}`)
  await expect(page.getByRole('heading', { name: 'Locked.' })).toBeVisible()
  await page.getByLabel('Password', { exact: true }).fill(ANN.password)
  await page.getByRole('button', { name: 'Unlock' }).click()
  await expect(page.getByRole('heading', { name: 'Disk full on nas01' })).toBeVisible()
  expect(problems).toEqual([])
  await ctx.close()
})

test('Sign out in one tab signs the others out, and ends the session', async ({ browser }) => {
  const { ctx, problems } = await fresh(browser)
  const one = await ctx.newPage()
  await signIn(one)
  const two = await ctx.newPage()
  await two.goto('/inbox')
  await one.goto('/settings')
  const out = one.waitForResponse((r) => r.url().endsWith('/api/v1/auth/logout'))
  await one.getByRole('button', { name: /^Sign out$/ }).last().click()
  // No Clear-Site-Data: browsers hold that answer back while they clear
  // (SEC3 A1, e2e/sec/device.sec.spec.ts).
  expect((await (await out).allHeaders())['clear-site-data']).toBeUndefined()
  // The tab that signed out goes to the sign-in screen with no way back.
  // The other one is told by the tab, or finds out first from its own
  // requests (its live stream ends with the session): either way it is on
  // the sign-in screen, at most with a way back to the page it was on.
  await expect(one).toHaveURL(/\/login$/)
  await expect(two).toHaveURL(/\/login(\?next=%2F[^&]*)?$/)
  for (const p of [one, two]) {
    await expect(p.getByRole('button', { name: 'Sign in' })).toBeVisible()
  }
  expect((await two.request.get('/api/v1/auth/me')).status()).toBe(401)
  expect((await one.request.get('/api/v1/auth/me')).status()).toBe(401)
  expect(problems).toEqual([])
  await ctx.close()
})

test('a shared computer: locks after 15 minutes, a cookie that goes with the browser, no notifications', async ({ browser }) => {
  // The server's lock is 15 minutes here too; make it Never to show the
  // shared computer locks anyway.
  const admin = await apiRequest.newContext({ baseURL: ORIGIN })
  expect((await admin.post('/api/v1/auth/login', { data: ADMIN })).status()).toBe(200)
  expect((await admin.patch('/api/v1/admin/settings', { data: { sign_in: { lock_after: 0 } } })).status()).toBe(200)
  const { ctx, problems } = await fresh(browser)
  const page = await ctx.newPage()
  await signIn(page, ANN, true)
  const cookie = (await ctx.cookies()).find((c) => c.name === 'skirl_session')
  expect(cookie?.expires, 'the session cookie ends when the browser closes').toBe(-1)
  const me = (await (await page.request.get('/api/v1/auth/me')).json()) as { session: { kind: string; lock_after: number } }
  expect(me.session).toMatchObject({ kind: 'shared', lock_after: 900 })
  await page.goto('/settings/notifications')
  await expect(page.getByRole('heading', { name: 'No notifications on a shared computer.' })).toBeVisible()
  await page.goto('/settings/sign-in')
  await expect(page.getByText('Shared computer.', { exact: false }).first()).toBeVisible()
  // The tab stays open, unused: its requests say the browser is there
  // (an open tab's stream does so every 45 seconds), so it locks rather
  // than ends.
  for (let i = 0; i < 4; i++) {
    await pass(3 * MIN, ctx)
    expect((await page.request.get('/api/v1/topics')).status()).toBe(200)
  }
  await pass(3 * MIN + 5_000, ctx)
  await expect(page.getByRole('heading', { name: 'Locked.' })).toBeVisible()
  // The browser gone (nothing seen of it for 15 minutes): the session ended.
  await pass(15 * MIN, ctx)
  const gone = await page.request.get('/api/v1/auth/me')
  expect(((await gone.json()) as { code: number }).code).toBe(40101)
  expect((await admin.patch('/api/v1/admin/settings', { data: { sign_in: { lock_after: 900 } } })).status()).toBe(200)
  await admin.dispose()
  expect(problems).toEqual([])
  await ctx.close()
})

test('the installed app stays signed in after any idle time and past the absolute limit', async ({ browser }) => {
  // The installed app: display-mode standalone, as the Home Screen app and
  // an installed app on Android or a computer report it.
  const { ctx, problems } = await fresh(browser, () => {
    const real = window.matchMedia.bind(window)
    window.matchMedia = (q: string) => {
      const m = real(q)
      if (!q.includes('display-mode: standalone')) return m
      return Object.defineProperties(Object.create(m) as MediaQueryList, { matches: { value: true }, media: { value: q } })
    }
  }, false) // the installed app sets no timer of its own to move: only the server's clock moves
  const page = await ctx.newPage()
  await signIn(page)
  const me = (await (await page.request.get('/api/v1/auth/me')).json()) as { session: { kind: string; lock_after: number } }
  expect(me.session).toMatchObject({ kind: 'installed', lock_after: 0 })
  const cookie = (await ctx.cookies()).find((c) => c.name === 'skirl_session')
  expect(cookie?.expires ?? 0, 'a cookie for 400 days').toBeGreaterThan(Date.now() / 1000 + 390 * 86_400)
  // 31 days without use: past a browser tab's 30 days, and past every lock.
  await pass(31 * 24 * 60 * MIN)
  await page.reload()
  await expect(page.getByRole('heading', { name: 'Disk full on nas01' })).toBeVisible()
  expect((await page.request.get('/api/v1/auth/me')).status()).toBe(200)
  await page.goto('/settings/sign-in')
  await expect(page.getByText('Installed app.')).toBeVisible()
  expect(problems).toEqual([])
  await ctx.close()
})
