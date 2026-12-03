// SPDX-License-Identifier: AGPL-3.0-only

// What groups.spec.ts runs on (docs/specs/RC7.md, section 3, item 2):
// RC6's burst harness (e2e/burst.ts: a Skirl of its own with the real rate
// limits on, the person's requests counted from the server's log), with
// the e2e build's message clock (SKIRL_E2E_MESSAGE_CLOCK,
// internal/server/clock_e2e.go), so a group's quiet time passes in a jump,
// and devices of every engine Skirl tells apart:
// - desk: a real Chromium service worker. The page's push subscription is
//   stubbed (fakepush.ts, stubSubscription) and turned on in the app as a
//   person does; each push the stand-in push service decrypts is handed to
//   the worker through DevTools, which shows it, replaces it by its tag
//   and posts its receipt.
// - phone-1 to phone-3 (Chrome on Android), iphone (Safari on iOS) and
//   firefox: stand-ins that confirm each push as the worker does
//   (sw/payload.ts, sw/report.ts), as RC6's four. The push service is the
//   test's for all of them (the e2e build sends to one host only), so each
//   is told apart by the User-Agent it registered with, as Skirl does for
//   a push service it does not know (DESIGN 5, "Per engine").

import { mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { type APIRequestContext, type Browser, type BrowserContext, expect, type Locator, type Page, request as apiRequest } from '@playwright/test'
import { receiptOf } from '../src/sw/payload.ts'
import { reporter, sendReceipt } from '../src/sw/report.ts'
import { ADMIN, type Client, Requests, type Run, TOPIC } from './burst.ts'
import { FakePushService, stubSubscription, workerDelivery } from './fakepush.ts'
import { startSkirl } from './firstload.ts'
import { watch } from './helpers.ts'
import { SETUP_HEADERS } from './setupToken.ts'

export type Engine = 'chromium' | 'firefox' | 'webkit'

/** The User-Agents the devices register with (Skirl reads a device's engine from it for a push service it does not know). */
export const UA = {
  android: 'Mozilla/5.0 (Linux; Android 15; Pixel 9) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/141.0.0.0 Mobile Safari/537.36',
  desktop: 'Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/141.0.0.0 Safari/537.36',
  iphone: 'Mozilla/5.0 (iPhone; CPU iPhone OS 26_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.0 Mobile/15E148 Safari/604.1',
  firefox: 'Mozilla/5.0 (X11; Linux x86_64; rv:145.0) Gecko/20100101 Firefox/145.0',
}

/** The stand-ins: the three Chromium phones the main assertions are on, besides desk, and one device of each other engine. */
const STAND_INS: { name: string; engine: Engine; ua: string; platform: string }[] = [
  { name: 'phone-1', engine: 'chromium', ua: UA.android, platform: 'Android' },
  { name: 'phone-2', engine: 'chromium', ua: UA.android, platform: 'Android' },
  { name: 'phone-3', engine: 'chromium', ua: UA.android, platform: 'Android' },
  { name: 'iphone', engine: 'webkit', ua: UA.iphone, platform: 'iOS' },
  { name: 'firefox', engine: 'firefox', ua: UA.firefox, platform: 'Linux' },
]

export type Device = { name: string; engine: Engine; id: number; real: boolean }

/** What a push's notification says (Skirl's declarative JSON, as the stand-in decrypted it). */
export type Note = {
  title?: string
  body?: string
  tag?: string
  silent?: boolean
  navigate?: string
  data?: { skirl?: { id?: string; receipt?: string; group?: { seq: number; count: number; update: boolean } } }
}

/** One push as a device got it: ms since the run began, and the Topic header it came with. */
export type Push = { device: string; at: number; note: Note; topic: string }

export const groupOf = (p: Push) => p.note.data?.skirl?.group
/** DESIGN 5: an alert is not silent and not an update; an update is both. */
export const isAlert = (p: Push) => groupOf(p)?.update === false && p.note.silent !== true
export const isUpdate = (p: Push) => groupOf(p)?.update === true && p.note.silent === true

export type GroupsRun = Run & {
  devices: Device[]
  pushes: Push[]
  /** The person's one page, on the real worker's browser. */
  desk: Client
  /** A token that may read the topic (the /json subscriber). */
  reader: string
  /** Moves the server's message and push clocks, and each context's, forward. */
  pass: (seconds: number, ...contexts: BrowserContext[]) => Promise<void>
}

/**
 * The run: a Skirl with rate limits on and its message clock at 0, the
 * first admin (the person), the topic, a sender token and a reader token,
 * the five stand-ins, and desk: signed in, notifications turned on in the
 * app, its worker confirming the test notification. The clock file is
 * the server's alone: SKIRL_E2E_MESSAGE_CLOCK is set only while it starts.
 */
export async function startGroupsRun(browser: Browser, port: number, name: string, pushPort: number): Promise<GroupsRun> {
  const origin = `http://127.0.0.1:${port}`
  const clockDir = mkdtempSync(join(tmpdir(), 'skirl-e2e-groups-clock-'))
  const clockFile = join(clockDir, 'offset')
  let offset = 0
  writeFileSync(clockFile, '0')
  const before = process.env.SKIRL_E2E_MESSAGE_CLOCK
  process.env.SKIRL_E2E_MESSAGE_CLOCK = clockFile
  let skirl: { stop: () => void }
  try {
    skirl = await startSkirl(port, name, { rateLimits: true })
  } finally {
    if (before === undefined) delete process.env.SKIRL_E2E_MESSAGE_CLOCK
    else process.env.SKIRL_E2E_MESSAGE_CLOCK = before
  }
  const rec = new Requests()
  const fake = new FakePushService(pushPort)
  const apis: APIRequestContext[] = []
  const contexts: BrowserContext[] = []
  const stop = async () => {
    for (const a of apis) await a.dispose()
    for (const c of contexts) await c.close().catch(() => {})
    try {
      await fake.stop()
    } finally {
      skirl.stop()
      rmSync(clockDir, { recursive: true, force: true })
    }
  }
  try {
    await fake.start()
    const setup = await apiRequest.newContext({ baseURL: origin })
    apis.push(setup)
    expect((await rec.call(setup, 'setup', 'POST', '/api/v1/setup/admin', { ...ADMIN, display_name: 'Owner' }, SETUP_HEADERS)).status(), 'first admin').toBe(201)
    expect((await rec.call(setup, 'setup', 'POST', '/api/v1/topics', { name: TOPIC })).status(), 'the topic').toBe(201)
    expect((await rec.call(setup, 'setup', 'PUT', `/api/v1/topics/${TOPIC}/subscription`, {})).status(), 'subscribed').toBeLessThan(300)
    // A token that can read is made with the password (SEC3, AUTH7).
    const tokenOf = async (label: string, read: boolean) => {
      const body = { name: label, topic: TOPIC, can_read: read, can_publish: !read, ...(read ? { password: ADMIN.password } : {}) }
      const res = await rec.call(setup, 'setup', 'POST', '/api/v1/tokens', body)
      expect(res.status(), `the ${label} token`).toBe(201)
      return ((await res.json()) as { token: string }).token
    }
    const token = await tokenOf('wazuh', false)
    const reader = await tokenOf('reader', true)

    const pushes: Push[] = []
    const receipts = { posted: 0, refused: 0, failed: 0 }
    const build = await fetch(`${origin}/build.json`).then(
      (r) => (r.ok ? r.json().then((j: { build?: string }) => j.build ?? '') : ''),
      () => '',
    )
    // As burst.ts: each stand-in's push confirmed as the worker confirms it.
    const net = {
      keepalive: false,
      build,
      fetch: async (path: string, init: RequestInit) => {
        const r = rec.add('devices', 'POST', path.replace(/[^/]{22}$/, '…'), 'address')
        receipts.posted++
        try {
          const res = await fetch(`${origin}${path}`, init)
          r.status = res.status
          if (res.status === 429) receipts.refused++
          return res
        } catch (err) {
          r.status = -1
          receipts.failed++
          throw err
        }
      },
    }
    let toWorker: ((plaintext: string) => Promise<void>) | null = null
    // The stand-in push service calls this right after it noted the push
    // (fakepush.ts, handle): the newest it received is this one.
    fake.deliver = async (plaintext) => {
      const got = fake.received.at(-1)
      if (!got) return
      const n = (got.payload.notification ?? {}) as Note
      const topic = got.headers.topic
      pushes.push({ device: got.name, at: rec.now(), note: n, topic: Array.isArray(topic) ? topic.join(',') : (topic ?? '') })
      if (got.name === 'desk') {
        if (toWorker) await toWorker(plaintext)
        return
      }
      const t = receiptOf(plaintext, null)
      void sendReceipt(net, t, reporter(net, t))
    }

    const devices: Device[] = []
    for (const s of STAND_INS) {
      const phone = await apiRequest.newContext({ baseURL: origin, userAgent: s.ua })
      apis.push(phone)
      expect((await rec.call(phone, s.name, 'POST', '/api/v1/auth/login', ADMIN)).status(), `${s.name} signs in`).toBe(200)
      const sub = fake.subscription(s.name)
      const body = { endpoint: sub.endpoint, keys: { p256dh: sub.p256dh, auth: sub.auth }, label: s.name, platform: s.platform, installed: true }
      const res = await rec.call(phone, s.name, 'POST', '/api/v1/devices', body, { Origin: origin })
      expect(res.status(), `${s.name} registers`).toBe(201)
      devices.push({ name: s.name, engine: s.engine, id: ((await res.json()) as { id: number }).id, real: false })
    }

    // desk: the person's browser, with the app open and notifications on.
    const ctx = await browser.newContext({ baseURL: origin, userAgent: UA.desktop, permissions: ['notifications'], viewport: { width: 1440, height: 960 } })
    contexts.push(ctx)
    const problems = await watch(ctx)
    watchDesk(rec, ctx, origin)
    const sub = fake.subscription('desk')
    await ctx.addInitScript(stubSubscription, { endpoint: sub.endpoint, p256dh: sub.p256dh, auth: sub.auth })
    // The page's clock moves with the server's (pass): Playwright's, which
    // runs in real time until it is moved.
    await ctx.clock.install()
    const page = await ctx.newPage()
    expect((await rec.call(page.request, 'desk', 'POST', '/api/v1/auth/login', ADMIN)).status(), 'desk signs in').toBe(200)
    await page.goto('/settings/notifications')
    toWorker = await workerDelivery(await ctx.newCDPSession(page), origin)
    await page.getByRole('button', { name: 'Turn on notifications' }).click()
    await expect(page.getByRole('heading', { name: 'This device is receiving.', exact: true })).toBeVisible()
    await expect(page.getByText('Last notification arrived just now.')).toBeVisible({ timeout: 15_000 })
    const mine = (await (await page.request.get('/api/v1/devices')).json()) as { id: number; session?: string }[]
    const deskID = mine.find((d) => d.session === 'this')?.id
    expect(deskID, 'desk is registered').toBeDefined()
    devices.push({ name: 'desk', engine: 'chromium', id: deskID ?? 0, real: true })

    const pass = async (seconds: number, ...moved: BrowserContext[]) => {
      offset += seconds
      writeFileSync(clockFile, String(offset))
      await new Promise((r) => setTimeout(r, 250)) // the server reads the file at most every 100 ms
      for (const c of moved) await c.clock.fastForward(seconds * 1000)
    }
    return { name, origin, rec, fake, token, receipts, stop, devices, pushes, desk: { name: 'desk', ctx, page, problems }, reader, pass }
  } catch (err) {
    await stop()
    throw err
  }
}

/**
 * As Requests.watch, desk's page as client "desk" and its service worker
 * as "desk worker": RC6's bound is what one open page may make, and the
 * worker's receipts are the device's (the stand-ins' are "devices").
 */
function watchDesk(rec: Requests, ctx: BrowserContext, origin: string) {
  const open = new Map<object, ReturnType<Requests['add']>>()
  ctx.on('request', (q) => {
    const u = new URL(q.url())
    if (u.origin !== origin) return
    const worker = q.serviceWorker() !== null
    const who = worker || u.pathname.startsWith('/v1/') || u.pathname === '/api/v1/auth/login' ? 'address' : 'person'
    open.set(q, rec.add(worker ? 'desk worker' : 'desk', q.method(), u.pathname, who))
  })
  ctx.on('response', (res) => {
    const r = open.get(res.request())
    if (r) r.status = res.status()
  })
  ctx.on('requestfailed', (q) => {
    const r = open.get(q)
    if (r && r.status === 0) r.status = -1
  })
}

/** One message sent to the topic with the person's token, as Wazuh's script sends; its id and time from the answer. */
export async function publish(run: GroupsRun, title: string, body: string): Promise<{ status: number; id: string; time: number; at: number }> {
  const r = run.rec.add('sender', 'POST', `/${TOPIC}`, 'person')
  let id = ''
  let time = 0
  try {
    const res = await fetch(`${run.origin}/${TOPIC}`, { method: 'POST', headers: { Authorization: `Bearer ${run.token}`, Title: title }, body })
    r.status = res.status
    if (res.ok) ({ id, time } = (await res.json()) as { id: string; time: number })
    else await res.arrayBuffer()
  } catch {
    r.status = -1
  }
  return { status: r.status, id, time, at: run.rec.now() }
}

/** One line of the ntfy /json stream. */
export type Wire = { id: string; event: string; title?: string; message?: string } & Record<string, unknown>

/** An ntfy client on the topic's /json stream with the reader token, from its open event on; close() ends it. */
export async function subscribeJSON(run: GroupsRun): Promise<{ lines: Wire[]; close: () => void }> {
  const lines: Wire[] = []
  const ac = new AbortController()
  const res = await fetch(`${run.origin}/${TOPIC}/json`, { headers: { Authorization: `Bearer ${run.reader}` }, signal: ac.signal })
  expect(res.status, 'the /json subscriber').toBe(200)
  const body = res.body
  if (!body) throw new Error('no body on /json')
  void (async () => {
    const reader = body.pipeThrough(new TextDecoderStream()).getReader()
    let rest = ''
    try {
      for (;;) {
        const { value, done } = await reader.read()
        if (done) return
        rest += value
        let nl: number
        while ((nl = rest.indexOf('\n')) >= 0) {
          const line = rest.slice(0, nl).trim()
          rest = rest.slice(nl + 1)
          if (line) lines.push(JSON.parse(line) as Wire)
        }
      }
    } catch {
      /* closed */
    }
  })()
  await expect.poll(() => lines.some((l) => l.event === 'open'), { message: 'the /json stream opened', timeout: 5000 }).toBe(true)
  return { lines, close: () => ac.abort() }
}

/**
 * The messages of the group of id: every page of GET /messages/{id}/group,
 * the largest the route gives (100), newest first; and the pages' statuses.
 */
export async function groupPages(page: Page, id: string) {
  type M = { id: string; seq: number; message: string; group?: { seq: number; count: number } }
  const messages: M[] = []
  const statuses: number[] = []
  let next = ''
  for (let i = 0; i < 50; i++) {
    const res = await page.request.get(`/api/v1/messages/${id}/group?limit=100${next ? `&before=${encodeURIComponent(next)}` : ''}`)
    statuses.push(res.status())
    if (!res.ok()) break
    const p = (await res.json()) as { messages: M[]; next: string }
    messages.push(...p.messages)
    if (!p.next || p.messages.length === 0) break
    next = p.next
  }
  return { messages, statuses }
}

/**
 * The group's list in the app: opens the group's row (r, its heading's
 * button named by title) and pages its list of the other messages
 * ("Load more of this group") to the end. Each message it shows, by id,
 * with the text it shows; the row's own message is not among them.
 */
export async function groupInApp(r: Locator, title: string): Promise<{ id: string; text: string }[]> {
  await r.getByRole('button', { name: title }).first().click()
  const list = r.locator('.group-list')
  await expect(list, "the group's list opens under its row").toBeVisible()
  const items = list.locator('li[data-message]')
  await expect(items.first()).toBeVisible({ timeout: 10_000 })
  const more = list.getByRole('button', { name: 'Load more of this group' })
  for (let i = 0; i < 50 && (await more.isVisible()); i++) {
    const n = await items.count()
    await more.click()
    await expect.poll(() => items.count(), { message: 'the next page of the group', timeout: 10_000 }).toBeGreaterThan(n)
  }
  return items.evaluateAll((els) => els.map((e) => ({ id: (e as HTMLElement).dataset.message ?? '', text: e.querySelector('.group-item-text')?.textContent ?? '' })))
}

/** The delivery of message id to device, as its lines show it. */
export async function deliveryOf(page: Page, id: string, device: number): Promise<{ status: string; received_at?: number } | undefined> {
  const res = await page.request.get(`/api/v1/messages/${id}/deliveries`)
  expect(res.status(), `deliveries of ${id}`).toBe(200)
  return ((await res.json()) as { device_id: number; status: string; received_at?: number }[]).find((d) => d.device_id === device)
}

/** Runs f over items, at most n at once. */
export async function inTurn<T, R>(items: T[], n: number, f: (t: T) => Promise<R>): Promise<R[]> {
  const out: R[] = []
  let next = 0
  await Promise.all(
    Array.from({ length: n }, async () => {
      while (next < items.length) {
        const i = next++
        out[i] = await f(items[i])
      }
    }),
  )
  return out
}
