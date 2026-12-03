// SPDX-License-Identifier: AGPL-3.0-only

// What the burst specs share (docs/specs/RC6.md, section 2, item 5: a
// burst of messages cannot make the app refuse its own person). A Skirl
// of its own with the real rate limits on; one topic; four of the
// person's devices, stand-ins that confirm each push as the service
// worker does; the person's pages; a sender with the person's token. Every
// request is counted per client, and the person's allowance is worked out
// from the server's log with the server's own numbers.
//
// Both run in real time. The rate limiter's clock is the real one (the e2e
// build's SKIRL_E2E_CLOCK moves only sessions'), so are the change events'
// window (internal/api/live.go) and every request's own time; Playwright's
// clock jumps a page's timers (each due one fires once). Moved together
// by jumps, the pages would make fewer background requests between two
// messages than in real time: an easier run than the incident.

import { mkdirSync, readFileSync, writeFileSync } from 'node:fs'
import { type APIRequestContext, type Browser, type BrowserContext, expect, type Page, request as apiRequest } from '@playwright/test'
import { receiptOf } from '../src/sw/payload.ts'
import { reporter, sendReceipt } from '../src/sw/report.ts'
import { FakePushService } from './fakepush.ts'
import { startSkirl } from './firstload.ts'
import { row, watch } from './helpers.ts'
import { SETUP_HEADERS } from './setupToken.ts'

/**
 * A signed-in person's allowance (internal/ratelimit, DefaultConfig,
 * Authenticated): 600 at once, one back every 500 ms, counted per person
 * across every tab, device and token. Up to 1.0.0-rc.5 it was the only one,
 * sends included. From RC6 a person has a second with the same numbers
 * for the app's reads (ratelimit.AllowAppRead, internal/api/requests.go
 * appRead: GET or HEAD on /api/v1 with a live session cookie and no token,
 * the event stream included); the app's writes, tokens, passwords and the
 * ntfy routes stay in the first. The levels are worked out both ways: as
 * one allowance (rc.5's rule) and as the two (RC6's).
 */
export const PERSON = { burst: 600, everyMs: 500 }

/** One request as a client made it: ms since the run began; status 0 while unanswered, -1 if it failed. */
export type Req = { client: string; at: number; method: string; path: string; status: number; who: 'person' | 'address' }

/**
 * Whether a request takes from an allowance: the native API and the ntfy
 * routes do; the web app's own files (the page, its scripts, the worker,
 * icons) do not (they are not behind internal/api's native or ntfy).
 */
export const limited = (r: Pick<Req, 'path'>) => /^\/(api|v1)\//.test(r.path) || r.path === `/${TOPIC}`

/** Whose allowance a page's request takes from: its session's, except the ntfy routes (no cookie is read there) and signing in. */
function whose(path: string): Req['who'] {
  return path.startsWith('/v1/') || path === '/api/v1/auth/login' ? 'address' : 'person'
}

export const TOPIC = 'burst'
export const ADMIN = { username: 'owner', password: 'owner-not-a-real-password' }

/** The person's clients: the three open pages, and the one that opens the topic now and then. */
export const PAGES = ['topic', 'diagnostics', 'overview'] as const
export type PageName = (typeof PAGES)[number]
export const PATHS: Record<PageName, string> = { topic: `/topics/${TOPIC}`, diagnostics: '/admin/diagnostics', overview: '/admin/overview' }

/** Every request of the run, by client. */
export class Requests {
  readonly all: Req[] = []
  readonly t0 = Date.now()
  now = () => Date.now() - this.t0

  add(client: string, method: string, path: string, who: Req['who']): Req {
    const r: Req = { client, at: this.now(), method, path, status: 0, who }
    this.all.push(r)
    return r
  }

  /** Counts every same-origin request a context's pages and worker make. */
  watch(ctx: BrowserContext, client: string, origin: string) {
    const open = new Map<object, Req>()
    ctx.on('request', (q) => {
      const u = new URL(q.url())
      if (u.origin !== origin) return
      open.set(q, this.add(client, q.method(), u.pathname, whose(u.pathname)))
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

  /** A request made from the test with a context's cookies, counted as that client's. */
  async call(api: APIRequestContext, client: string, method: 'GET' | 'POST' | 'PUT', path: string, data?: unknown, headers?: Record<string, string>) {
    const r = this.add(client, method, path, whose(path))
    const res = await api.fetch(path, { method, data, headers })
    r.status = res.status()
    return res
  }

  /** The 429s each client was answered, as it saw them (a request it cancelled is not among them). */
  refusedSeen(): Record<string, number> {
    const out: Record<string, number> = {}
    for (const r of this.all) if (r.status === 429) out[r.client] = (out[r.client] ?? 0) + 1
    return out
  }

  /** Rate-limited requests per client per minute, from start to end (ms since t0); the last minute may be part of one. */
  perMinute(start: number, end: number): Record<string, number[]> {
    const out: Record<string, number[]> = {}
    const minutes = Math.max(1, Math.ceil((end - start) / 60_000))
    for (const r of this.all) {
      if (!limited(r) || r.at < start || r.at >= end) continue
      const row = (out[r.client] ??= Array<number>(minutes).fill(0))
      row[Math.floor((r.at - start) / 60_000)]++
    }
    return out
  }
}

/** The allowance's level, sampled, and the refusals so far. */
export type Level = { at: number; level: number; refused: number }

/**
 * The level of an allowance (burst at once, one back every everyMs) fed
 * these requests, as golang.org/x/time/rate fills it: continuously, up to
 * the burst; each answered request takes one, a 429 nothing. A 499 (a
 * request its browser cancelled) takes one too: the server charges one
 * cancelled after its credentials were read, not one before, and the log
 * cannot tell them apart, so the level is never above the server's.
 * Sampled from 0 to until every every ms.
 */
export function levels(reqs: { at: number; status: number }[], until: number, every: number, cfg = PERSON): Level[] {
  const mine = [...reqs].sort((a, b) => a.at - b.at)
  const out: Level[] = []
  let tokens = cfg.burst
  let last = mine[0]?.at ?? 0
  let refused = 0
  let i = 0
  const refill = (to: number) => {
    tokens = Math.min(cfg.burst, tokens + (to - last) / cfg.everyMs)
    last = to
  }
  for (let t = 0; t <= until; t += every) {
    for (; i < mine.length && mine[i].at <= t; i++) {
      const r = mine[i]
      refill(Math.max(last, r.at))
      if (r.status === 429) refused++
      else tokens = Math.max(0, tokens - 1)
    }
    refill(Math.max(last, t))
    out.push({ at: t, level: Math.floor(tokens), refused })
  }
  return out
}

/** One line of the server's request log (internal/server/logging.go). */
export type Logged = { at: number; method: string; path: string; status: number; ms: number }

const UNITS: Record<string, number> = { h: 3_600_000, m: 60_000, s: 1000, ms: 1, µs: 0.001, us: 0.001, ns: 0.000001 }
const duration = (d: string) => [...d.matchAll(/([\d.]+)(h|ms|m|s|µs|us|ns)/g)].reduce((n, [, v, u]) => n + Number(v) * UNITS[u], 0)

export function serverLog(name: string): Logged[] {
  const out: Logged[] = []
  for (const line of readFileSync(`e2e-results/server-${name}.log`, 'utf8').split('\n')) {
    const m = /^time=(\S+) level=\w+ msg=request method=(\S+) path=(\S+) status=(\d+) bytes=\d+ duration=(\S+) /.exec(line)
    if (m) out.push({ at: Date.parse(m[1]), method: m[2], path: m[3], status: Number(m[4]), ms: duration(m[5]) })
  }
  return out
}

/**
 * Whose a logged request is: the person's are the native API's (the
 * pages' and the setup's, with a session) and the sends to the topic
 * (the person's token). Signing in, the setup's first admin and the
 * devices' receipts (no cookie) are the address's; so are the ntfy
 * routes the pages use without credentials.
 */
export function personsLine(l: Logged): boolean {
  if (l.path === `/${TOPIC}`) return true
  if (!l.path.startsWith('/api/v1/')) return false
  return !l.path.startsWith('/api/v1/receipts/') && l.path !== '/api/v1/auth/login' && l.path !== '/api/v1/setup/admin'
}

/**
 * The person's requests by the server's log, each at its start (a line is
 * written when the request ends: a stream's at its close), in ms since t0.
 * The log, not the browsers' counts: a request the app cancels has
 * still reached the server and been answered. read: one RC6 counts
 * against the app's reads (every /api/v1 request here is made with a
 * session; the sender uses only the topic's ntfy route).
 */
export const personsRequests = (name: string, t0: number) =>
  serverLog(name)
    .filter(personsLine)
    .map((l) => ({ at: l.at - l.ms - t0, status: l.status, read: l.path.startsWith('/api/v1/') && (l.method === 'GET' || l.method === 'HEAD') }))

/** The allowances' levels: as one (rc.5) and as RC6's two, the app's reads and the rest. */
export function allowances(name: string, t0: number, until: number, every: number) {
  const all = personsRequests(name, t0)
  const one = levels(all, until, every)
  const reads = levels(all.filter((r) => r.read), until, every)
  const other = levels(all.filter((r) => !r.read), until, every)
  return one.map((l, i) => ({ at: l.at, one: l.level, reads: reads[i].level, other: other[i].level, refused: l.refused }))
}

/** The person's server: a Skirl with rate limits on, the first admin, a topic, a token and four devices confirming. */
export type Run = {
  name: string
  origin: string
  rec: Requests
  fake: FakePushService
  token: string
  receipts: { posted: number; refused: number; failed: number }
  stop: () => Promise<void>
}

export async function startRun(port: number, name: string, pushPort: number): Promise<Run> {
  const origin = `http://127.0.0.1:${port}`
  const skirl = await startSkirl(port, name, { rateLimits: true })
  const rec = new Requests()
  const fake = new FakePushService(pushPort)
  const apis: APIRequestContext[] = []
  const stop = async () => {
    for (const a of apis) await a.dispose()
    try {
      await fake.stop()
    } finally {
      skirl.stop()
    }
  }
  try {
    await fake.start()
    const setup = await apiRequest.newContext({ baseURL: origin })
    apis.push(setup)
    const made = await rec.call(setup, 'setup', 'POST', '/api/v1/setup/admin', { ...ADMIN, display_name: 'Owner' }, SETUP_HEADERS)
    expect(made.status(), 'first admin').toBe(201)
    expect((await rec.call(setup, 'setup', 'POST', '/api/v1/topics', { name: TOPIC })).status(), 'the topic').toBe(201)
    expect((await rec.call(setup, 'setup', 'PUT', `/api/v1/topics/${TOPIC}/subscription`, {})).status(), 'subscribed').toBeLessThan(300)
    const tok = await rec.call(setup, 'setup', 'POST', '/api/v1/tokens', { name: 'wazuh', topic: TOPIC, can_read: false, can_publish: true })
    expect(tok.status(), 'the sender token').toBe(201)
    const token = ((await tok.json()) as { token: string }).token
    // Four phones, each signed in on its own, each registering its device.
    for (let i = 1; i <= 4; i++) {
      const phone = await apiRequest.newContext({ baseURL: origin })
      apis.push(phone)
      expect((await rec.call(phone, `phone ${i}`, 'POST', '/api/v1/auth/login', ADMIN)).status(), 'phone signs in').toBe(200)
      const s = fake.subscription(`phone-${i}`)
      const body = { endpoint: s.endpoint, keys: { p256dh: s.p256dh, auth: s.auth }, label: `Phone ${i}`, platform: 'Android', installed: true }
      expect((await rec.call(phone, `phone ${i}`, 'POST', '/api/v1/devices', body, { Origin: origin })).status(), 'device').toBe(201)
    }
    const build = await fetch(`${origin}/build.json`).then(
      (r) => (r.ok ? r.json().then((j: { build?: string }) => j.build ?? '') : ''),
      () => '',
    )
    const receipts = { posted: 0, refused: 0, failed: 0 }
    // Each push the stand-in push service takes is confirmed as the
    // service worker confirms it (sw/handle.ts): the receipt token read
    // from the decrypted payload (sw/payload.ts) and posted by the
    // worker's own sendReceipt (sw/report.ts): POST
    // /api/v1/receipts/<token>, JSON, without cookies, from this machine's
    // address, at once and without holding the push service's answer.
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
    fake.deliver = async (plaintext) => {
      const t = receiptOf(plaintext, null)
      void sendReceipt(net, t, reporter(net, t))
    }
    return { name, origin, rec, fake, token, receipts, stop }
  } catch (err) {
    await stop()
    throw err
  }
}

/** A signed-in context of the person's, counted as client. */
export async function signedIn(browser: Browser, run: Run, client: string) {
  const ctx = await browser.newContext({ baseURL: run.origin })
  const problems = await watch(ctx)
  run.rec.watch(ctx, client, run.origin)
  const page = await ctx.newPage()
  expect((await run.rec.call(page.request, client, 'POST', '/api/v1/auth/login', ADMIN)).status(), `${client} signs in`).toBe(200)
  return { ctx, page, problems }
}

/** The title of message i: all the same length, so none is part of another's (and no two are repeats, RC7). */
export const title = (i: number) => `Burst ${String(i).padStart(4, '0')}`

/** One send to the topic with the person's token, as a script sends (ntfy's POST /<topic>). */
export async function send(run: Run, i: number): Promise<{ i: number; status: number; at: number }> {
  const r = run.rec.add('sender', 'POST', `/${TOPIC}`, 'person')
  try {
    const res = await fetch(`${run.origin}/${TOPIC}`, {
      method: 'POST',
      headers: { Authorization: `Bearer ${run.token}`, Title: title(i) },
      body: `Integrity checksum changed for file ${i}.`,
    })
    await res.arrayBuffer()
    r.status = res.status
  } catch {
    r.status = -1
  }
  return { i, status: r.status, at: run.rec.now() }
}

/**
 * Waits until an open page shows the newest message, at most ms: the
 * topic, its row; Overview, the messages of the last 24 hours (its
 * Messages card); Diagnostics, the notifications sent (its Deliveries
 * card: four per message, one per device). How long it took, or null.
 */
export async function shown(name: PageName, page: Page, newest: number, messages: number, ms: number): Promise<number | null> {
  const start = Date.now()
  const card = (cards: string, label: RegExp, part: string) => page.locator(`${cards} .diag-card`).filter({ hasText: label }).locator(part)
  try {
    if (name === 'topic') await expect(row(page, title(newest))).toBeVisible({ timeout: ms })
    else if (name === 'overview') await expect(card('.diag-cards', /^Messages/, '.diag-card-title')).toHaveText(`${messages} today`, { timeout: ms })
    else await expect(card('.diag-cards.is-checks', /^Deliveries/, '.diag-card-sub')).toContainText(`${messages * 4} sent,`, { timeout: ms })
    return Date.now() - start
  } catch {
    return null
  }
}

/** The fourth context opens the topic: how long until the newest message's row shows, or null past ms. */
export async function opens(page: Page, newest: number, ms: number): Promise<number | null> {
  const start = Date.now()
  try {
    await page.goto(PATHS.topic, { waitUntil: 'commit', timeout: ms })
    await expect(row(page, title(newest))).toBeVisible({ timeout: Math.max(1, ms - (Date.now() - start)) })
    return Date.now() - start
  } catch {
    return null
  } finally {
    await page.goto('about:blank')
  }
}

export type Client = { name: string; ctx: BrowserContext; page: Page; problems: string[] }

/**
 * The person's three pages, open, and the fourth context, signed in and
 * on about:blank. One message first, which every page shows and every
 * device confirms, and which the fourth context opens once (it has been
 * here before, as a person's browser has); then the allowance is let fill
 * as it would be with those tabs open before an incident.
 */
export async function openPages(browser: Browser, run: Run): Promise<{ pages: Client[]; opener: Client }> {
  const pages: Client[] = []
  for (const name of PAGES) {
    const c = await signedIn(browser, run, name)
    await c.page.goto(PATHS[name])
    pages.push({ name, ...c })
  }
  const opener = { name: 'opener', ...(await signedIn(browser, run, 'opener')) }
  expect((await send(run, 0)).status, 'the first message').toBe(200)
  for (const c of pages) expect(await shown(c.name as PageName, c.page, 0, 1, 15_000), `${c.name} shows the first message`).not.toBeNull()
  expect(await opens(opener.page, 0, 15_000), 'the fourth context opens the topic').not.toBeNull()
  await expect.poll(() => run.receipts.posted, { message: 'four receipts', timeout: 10_000 }).toBe(4)
  for (let waited = 0; waited < 60_000 && level(run) < PERSON.burst - 10; waited += 1000) await new Promise((r) => setTimeout(r, 1000))
  return { pages, opener }
}

/** The person's allowance now, by the server's log, counted as one (so both of RC6's are full too). */
export const level = (run: Run) => levels(personsRequests(run.name, run.rec.t0), run.rec.now(), 1000).at(-1)?.level ?? PERSON.burst

/** What the run measured, and what it failed. */
export type Findings = { numbers: Record<string, unknown>; failed: string[] }

/**
 * Closes the clients (their streams end and are logged), then reads the
 * counts and the server's log from start (ms since t0) on: the person's
 * 429s, the receipts, requests per client per minute against bound, the
 * allowance every sampleMs.
 */
export async function findings(run: Run, name: string, clients: Client[], start: number, end: number, bound: number, sampleMs: number): Promise<Findings> {
  for (const c of clients) await c.ctx.close()
  await new Promise((r) => setTimeout(r, 500))
  const failed: string[] = []
  const logged = serverLog(name)
  const refused = logged.filter((l) => l.status === 429 && personsLine(l))
  const byPath: Record<string, number> = {}
  for (const l of refused) byPath[`${l.method} ${l.path}`] = (byPath[`${l.method} ${l.path}`] ?? 0) + 1
  if (refused.length > 0) failed.push(`the server refused the person ${refused.length} times: ${JSON.stringify(byPath)}`)
  const r = run.receipts
  if (r.refused + r.failed > 0) failed.push(`receipts: ${r.refused} of ${r.posted} refused, ${r.failed} failed`)
  const minutes = run.rec.perMinute(start, end)
  for (const c of clients) {
    const counts = minutes[c.name] ?? []
    if (counts.some((n) => n > bound)) failed.push(`${c.name} made ${Math.max(...counts)} requests in a minute, over ${bound}`)
    if (c.problems.length > 0) failed.push(`${c.name}: console errors: ${c.problems.slice(0, 5).join(' | ')}`)
  }
  const samples = allowances(name, run.rec.t0, end, sampleMs)
    .filter((l) => l.at >= start - sampleMs)
    .map(({ at, ...l }) => ({ s: Math.round((at - start) / 1000), ...l }))
  const low = (k: 'one' | 'reads' | 'other') => Math.min(...samples.map((l) => l[k]))
  const numbers = {
    personRefusedByServer: byPath,
    addressRefusedByServer: logged.filter((l) => l.status === 429 && !personsLine(l)).length,
    refusedSeenPerClient: run.rec.refusedSeen(),
    receipts: r,
    perClientPerMinute: minutes,
    bound,
    allowance: samples,
    lowest: { one: low('one'), reads: low('reads'), other: low('other') },
  }
  return { numbers, failed }
}

/** Writes the run's numbers to e2e-results/burst-<name>.json and prints a summary. */
export function report(name: string, data: Record<string, unknown>) {
  mkdirSync('e2e-results', { recursive: true })
  writeFileSync(`e2e-results/burst-${name}.json`, JSON.stringify(data, null, 2))
  console.log(`burst ${name}: ${JSON.stringify(data, null, 1)}`)
}
