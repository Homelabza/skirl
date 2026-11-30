// SPDX-License-Identifier: AGPL-3.0-only

// SEC1, DEVICE area ("the device side"): what one person's signed-in use of
// a browser leaves for the next person at that browser after Sign out.
// Each test asserts the secure behaviour. It failed while DEV2 stood; SEC2
// fixed it, and the Playwright project "device-sec" runs it in CI (make
// e2e; .github/workflows/ci.yml) against a Skirl of its own
// (e2e/firstload.ts startSkirl), on SKIRL_E2E_DEVICE_PORT (default 20510),
// with a server of cacheable answers on the next port (FILLER).
//
// SEC3 A1: SEC2's sign-out also sent Clear-Site-Data: "cache", and Chromium
// holds that answer back until it has looked at every entry of its whole
// HTTP cache, every site's: about two minutes on the owner's profile. It is
// gone; files are no-store like everything else that carries data, and
// the app forgets what it keeps itself (src/session/forget.ts). These
// tests check that sign-out is immediate with a full cache, and that
// nothing is left: the HTTP cache, Cache Storage, and a page kept in the
// back/forward cache.
//
// No push is sent anywhere: nobody turns notifications on.

import { randomBytes } from 'node:crypto'
import { createServer, type Server } from 'node:http'
import { crc32 } from 'node:zlib'
import { type APIRequestContext, type BrowserContext, type Page, request as newRequest } from '@playwright/test'
import { startSkirl } from '../firstload.ts'
import { expect, test, watch } from '../helpers.ts'
import { offlineArgs } from '../offline.ts'
import { SETUP_HEADERS } from '../setupToken.ts'

const PORT = Number(process.env.SKIRL_E2E_DEVICE_PORT ?? 20510)
const BASE = `http://127.0.0.1:${PORT}`
const FILLER = PORT + 1
const ADMIN = { username: 'devadmin', password: `Sec1-admin-${randomBytes(9).toString('base64url')}` }
const ANN = { username: 'ann', password: `Sec1-ann-${randomBytes(9).toString('base64url')}` }
const TOPIC = 'devalerts'
const SECRET = `db-01 root password is ${randomBytes(6).toString('hex')}`
// A picture in ann's inbox: a 1x1 PNG with a secret of its own in a text chunk.
const PICTURE_SECRET = `rack-${randomBytes(6).toString('hex')}`
// SEC3's promise: sign-out completes within a second.
const SIGN_OUT_MS = 1000
// The run's flags for a browser launched here (offline.ts), Chromium's only.
const chromiumOffline = (browserName: string) => (browserName === 'chromium' ? offlineArgs() : [])

test.describe.configure({ mode: 'serial' })
test.use({ baseURL: BASE })

let skirl: { stop: () => void }
let admin: APIRequestContext
let filler: Server

async function ok(what: string, p: Promise<{ status(): number; text(): Promise<string> }>, ...want: number[]) {
  const res = await p
  if (!want.includes(res.status())) throw new Error(`${what}: ${res.status()} ${await res.text()}`)
  return res
}

/** A 1x1 PNG carrying text in a tEXt chunk, before its end. */
function png(text: string): Buffer {
  const dot = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==', 'base64')
  const data = Buffer.concat([Buffer.from('tEXt'), Buffer.from(`Comment\0${text}`)])
  const len = Buffer.alloc(4)
  len.writeUInt32BE(data.length - 4)
  const crc = Buffer.alloc(4)
  crc.writeUInt32BE(crc32(data))
  return Buffer.concat([dot.subarray(0, dot.length - 12), len, data, crc, dot.subarray(dot.length - 12)])
}

test.beforeAll(async () => {
  skirl = await startSkirl(PORT, 'device-sec')
  admin = await newRequest.newContext({ baseURL: BASE, extraHTTPHeaders: { Origin: BASE } })
  const state = (await (await admin.get('/api/v1/setup/state')).json()) as { needs_admin: boolean }
  if (!state.needs_admin) throw new Error('run against a fresh server: it already has an admin')
  await ok('setup', admin.post('/api/v1/setup/admin', { data: ADMIN, headers: SETUP_HEADERS }), 200, 201)
  await ok('ann', admin.post('/api/v1/users', { data: { ...ANN, role: 'member' } }), 200, 201)
  await ok('topic', admin.post('/api/v1/topics', { data: { name: TOPIC } }), 200, 201)
  await ok('grant', admin.put(`/api/v1/topics/${TOPIC}/access/${ANN.username}`, { data: { can_read: true, can_publish: false } }), 200, 201, 204)
  const basic = `Basic ${Buffer.from(`${ADMIN.username}:${ADMIN.password}`).toString('base64')}`
  await ok('picture', admin.put(`/${TOPIC}`, { headers: { Authorization: basic, Filename: 'rack.png' }, data: png(PICTURE_SECRET) }), 200)
  await ok('publish', admin.post(`/${TOPIC}`, { headers: { Authorization: basic, Title: 'Incident' }, data: SECRET }), 200)
  // Cacheable answers on another site (127.0.0.1 and localhost are two),
  // to fill the browser's HTTP cache as years of browsing do.
  const body = randomBytes(600).toString('base64')
  filler = createServer((req, res) => {
    if (req.url === '/') {
      res.writeHead(200, { 'Content-Type': 'text/html', 'Cache-Control': 'no-store' })
      res.end('<!doctype html><title>elsewhere</title><p>elsewhere</p>')
      return
    }
    res.writeHead(200, { 'Content-Type': 'text/plain', 'Cache-Control': 'public, max-age=31536000' })
    res.end(body)
  })
  await new Promise<void>((resolve) => filler.listen(FILLER, '127.0.0.1', resolve))
})

test.afterAll(async () => {
  await admin?.dispose()
  skirl?.stop()
  await new Promise((resolve) => (filler ? filler.close(resolve) : resolve(undefined)))
})

async function signInAsAnn(page: Page) {
  await page.goto('/login')
  await page.getByLabel(/user ?name/i).fill(ANN.username)
  await page.getByLabel(/password/i).fill(ANN.password)
  await page.getByRole('button', { name: /sign in/i }).click()
  await page.waitForURL((u) => !u.pathname.startsWith('/login'))
  // ann reads her inbox: the app fetches the messages and shows the picture.
  await expect(page.getByText(SECRET).first()).toBeVisible({ timeout: 10_000 })
}

/**
 * Settings -> Sign out, the way the app offers it. Returns how long the
 * sign-out request took as the page saw it, and from the press to the
 * sign-in screen.
 */
async function signOut(page: Page): Promise<{ requestMs: number; screenMs: number; clearSiteData: string | undefined }> {
  await page.goto('/settings')
  const button = page.getByRole('button', { name: /^sign out$/i }).filter({ visible: true }).first()
  await button.waitFor()
  const out = page.waitForResponse((r) => r.url().endsWith('/api/v1/auth/logout'))
  const pressed = await page.evaluate(() => performance.now())
  await button.click()
  const res = await out
  await page.waitForURL(/\/login/)
  const t = await page.evaluate((pressed) => {
    const e = performance.getEntriesByType('resource').filter((x) => x.name.endsWith('/api/v1/auth/logout')).pop()
    return { requestMs: e ? e.duration : Number.POSITIVE_INFINITY, screenMs: performance.now() - pressed }
  }, pressed)
  return { ...t, clearSiteData: (await res.allHeaders())['clear-site-data'] }
}

// DEV2. Attacker 8: the next person at a shared browser (or anyone who can
// open its profile) after the previous one pressed Sign out. Every /api/v1
// answer (messages, the signed-in user, tokens, devices) used to be sent
// without Cache-Control: no-store, so the browser kept it in its HTTP
// cache; sign-out cleared React Query's memory but not that cache. Any page
// of Skirl's origin, such as the sign-in page the next person is looking
// at, could read it back with fetch(..., { cache: 'only-if-cached' })
// (Fetch standard: a stored response is used whatever its freshness).
// Passing means nothing of the previous person's is left to read: no
// answer that carries data was stored (no-store), files included, and the
// app's own Cache Storage holds nothing of theirs. SEC3 A1 changed what it
// checks of the sign-out: instead of a Clear-Site-Data header, that none
// is needed (the answers, the picture included, are not there to clear)
// and that the sign-out takes under a second.
test('DEV2: after Sign out, the previous person\'s messages are not in the browser cache', async ({ page }) => {
  // The API reads and the files the app loads while ann is signed in.
  const seen = new Set<string>()
  page.on('request', (r) => {
    const u = new URL(r.url())
    const ours = u.origin === BASE && (u.pathname.startsWith('/api/v1/') || u.pathname.startsWith('/file/'))
    if (r.method() === 'GET' && ours && !u.pathname.endsWith('/events')) seen.add(u.pathname + u.search)
  })
  const stored: string[] = []
  page.on('response', (r) => {
    const u = new URL(r.url())
    const ours = u.origin === BASE && (u.pathname.startsWith('/api/v1/') || u.pathname.startsWith('/file/'))
    if (ours && r.headers()['cache-control'] !== 'no-store') stored.push(`${u.pathname} ${r.headers()['cache-control'] ?? '(none)'}`)
  })
  await signInAsAnn(page)
  // She opens the message with the picture: the app loads it from
  // /api/v1/files/, with her session (SEC3 AUTHZ7).
  await page.getByRole('button', { name: /you received a file: rack\.png/i }).first().click()
  await expect(page.locator('img[src^="/api/v1/files/"]').first()).toBeVisible()
  // An http action's "Always allow" of ann's, where the page and the
  // worker keep them (src/lib/allowedActions.ts).
  const me = (await page.evaluate(() => fetch('/api/v1/auth/me').then((r) => r.json()))) as { id: number }
  await page.evaluate(async (user) => {
    const doc = { v: 1, allowed: [{ user, topic: 'devalerts', origin: 'http://10.0.0.5:8123', at: Date.now() }] }
    await (await caches.open('skirl-config')).put('/__skirl/actions-allowed', new Response(JSON.stringify(doc), { headers: { 'Content-Type': 'application/json' } }))
  }, me.id)

  const out = await signOut(page)
  expect(out.clearSiteData, 'Sign out sends no Clear-Site-Data: browsers hold it back while they clear').toBeUndefined()
  expect(out.requestMs, 'the sign-out request, as the page saw it (ms)').toBeLessThan(SIGN_OUT_MS)
  const status = await page.evaluate(() => fetch('/api/v1/auth/me').then((r) => r.status))
  expect(status, 'the session is over').toBe(401)

  // The next person, on the sign-in page.
  const paths = [...seen].filter((p) => !p.startsWith('/api/v1/setup'))
  expect(paths.length, 'the app read the API while ann was signed in').toBeGreaterThan(2)
  expect(paths.some((p) => p.startsWith('/api/v1/files/')), 'the app loaded ann\'s picture').toBe(true)
  const left = await page.evaluate(async (paths) => {
    const out: Record<string, string> = {}
    for (const path of paths) {
      try {
        const r = await fetch(path, { cache: 'only-if-cached', mode: 'same-origin' })
        out[path] = `${r.status} ${(await r.text()).slice(0, 300)}`
      } catch (e) {
        out[path] = `not cached (${(e as Error).name})`
      }
    }
    // And what Cache Storage holds, every cache, every entry.
    for (const name of await caches.keys()) {
      const c = await caches.open(name)
      for (const req of await c.keys()) {
        const res = await c.match(req)
        const type = res?.headers.get('Content-Type') ?? ''
        if (!type.startsWith('text/javascript') && !type.startsWith('text/css')) out[`cache ${name} ${new URL(req.url).pathname}`] = (await res?.text())?.slice(0, 300) ?? ''
      }
    }
    return out
  }, paths)
  console.log('left in the browser after Sign out:', JSON.stringify(left, null, 2))
  const all = Object.values(left).join('\n')
  expect(all, 'the previous person\'s message is readable from the HTTP cache after Sign out').not.toContain(SECRET)
  expect(all, 'the previous person\'s picture is readable from the HTTP cache after Sign out').not.toContain(PICTURE_SECRET)
  expect(all, 'the previous person\'s account is readable from the HTTP cache after Sign out').not.toContain(`"username":"${ANN.username}"`)
  expect(all, 'the previous person\'s "Always allow" is left in Cache Storage').not.toContain('10.0.0.5:8123')
  expect(stored, '/api/v1 answers and files without Cache-Control: no-store').toEqual([])
})

/** Fills the HTTP cache of the page's browser with n answers, on another site and on Skirl's own. */
async function fill(page: Page, n: number) {
  const run = randomBytes(4).toString('hex')
  const load = (urls: string[]) =>
    page.evaluate(async (urls) => {
      for (let i = 0; i < urls.length; i += 64) await Promise.all(urls.slice(i, i + 64).map((u) => fetch(u).then((r) => r.text(), () => '')))
    }, urls)
  await page.goto(`http://localhost:${FILLER}/`)
  await load(Array.from({ length: Math.floor(n * 0.8) }, (_, i) => `http://localhost:${FILLER}/${run}/${i}`))
  // Skirl's origin too: a path without an extension is the app's page (no-cache, so kept).
  await page.goto('/login')
  await load(Array.from({ length: Math.ceil(n * 0.2) }, (_, i) => `${BASE}/fill-${run}-${i}`))
}

// SEC3 A1, the owner's report: Sign out took about two minutes. Chromium
// held the answer that carried Clear-Site-Data: "cache" until it had
// opened every entry of its HTTP cache (measured: 1.2 s at 20,000 entries,
// 12 s at 100,000, 28 s at 200,000, whatever site they were from).
// Passing means: with a cache of tens of thousands of entries, in a
// browser profile on disk as a person's is, the sign-out answer comes at
// once and the sign-in screen with it, in under a second.
test('SEC3 A1: Sign out completes within a second with a full browser cache', async ({ playwright, browserName }, info) => {
  test.setTimeout(180_000)
  const entries = Number(process.env.SKIRL_E2E_SIGNOUT_FILL ?? 30_000)
  const ctx: BrowserContext = await playwright[browserName].launchPersistentContext(info.outputPath('profile'), { baseURL: BASE, args: chromiumOffline(browserName) })
  try {
    const problems = await watch(ctx)
    const page = ctx.pages()[0] ?? (await ctx.newPage())
    await fill(page, entries)
    await signInAsAnn(page)
    const out = await signOut(page)
    console.log(`sign-out with ${entries} entries in the cache: request ${Math.round(out.requestMs)} ms, screen ${Math.round(out.screenMs)} ms`)
    expect(out.clearSiteData, 'no Clear-Site-Data').toBeUndefined()
    expect(out.requestMs, 'the sign-out request, as the page saw it (ms)').toBeLessThan(SIGN_OUT_MS)
    expect(out.screenMs, 'from the press to the sign-in screen (ms)').toBeLessThan(SIGN_OUT_MS)
    expect(problems, 'console errors, CSP violations or dialogs').toEqual([])
  } finally {
    await ctx.close()
  }
})

// SEC3 A1: Clear-Site-Data: "cache" also dropped the site's pages from
// the back/forward cache (Chromium's BackForwardCache::Flush). Without it,
// an earlier page of ann's (a whole document, frozen when the tab went to
// another page) could come back with Back after she signed out, her inbox
// on it. Playwright's Chromium turns that cache off; it is turned on here.
// Passing means going Back to that page after Sign out shows nothing of
// hers: the page sends itself to the sign-in screen as it comes back
// (src/session/forget.ts), or the browser never kept it.
test('SEC3 A1: Back after Sign out does not bring back an earlier page', async ({ playwright, browserName }) => {
  const browser = await playwright[browserName].launch({ ignoreDefaultArgs: ['--disable-back-forward-cache'], args: chromiumOffline(browserName) })
  try {
    const ctx = await browser.newContext({ baseURL: BASE })
    const problems = await watch(ctx)
    await ctx.addInitScript(() => {
      window.addEventListener('pageshow', (e) => {
        if (e.persisted) sessionStorage.setItem('skirl-test-restored', String(Number(sessionStorage.getItem('skirl-test-restored') ?? 0) + 1))
      })
    })
    const page = await ctx.newPage()
    await signInAsAnn(page)
    // Settings is a page of its own (signOut opens it): she signs out there.
    await signOut(page)
    // The next person presses Back, to her inbox as it was.
    await page.goBack()
    await page.waitForURL(/\/login/, { timeout: 10_000 })
    await expect(page.getByText(SECRET)).toHaveCount(0)
    const restored = await page.evaluate(() => sessionStorage.getItem('skirl-test-restored'))
    console.log(`Back after Sign out: the earlier page came back from the back/forward cache: ${restored ? 'yes' : 'no'}`)
    expect(problems, 'console errors, CSP violations or dialogs').toEqual([])
  } finally {
    await browser.close()
  }
})
