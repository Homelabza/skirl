// SPDX-License-Identifier: AGPL-3.0-only

// SEC2 and SEC3, what a message can do to its reader
// (docs/security/review-2026-11.md, XSS2, XSS3, XSS4 and XSS6): the browser
// proofs, moved from e2e/sec/reader.sec.spec.ts, against a Skirl of its own
// on plain HTTP and behind TLS (e2e/tls.ts; the browser trusts the run's
// certificate by its key, so the service worker runs on HTTPS too). The
// sender is attacker 2: a publish-only token for one topic. Each test
// failed on 1.0.0-test.11 (XSS4 and XSS6 on 1.0.0-test.12) for the reason
// the review gives.
//
// The tests run in order; XSS3 is last (were it to fail, it would lock
// 127.0.0.1 out).

import { randomBytes } from 'node:crypto'
import { createServer, type IncomingMessage, type Server, type ServerResponse } from 'node:http'
import { createServer as createHTTPSServer } from 'node:https'
import type { AddressInfo } from 'node:net'
import { type APIRequestContext, type Browser, chromium, type Page, request as newRequest } from '@playwright/test'
import { startSkirl } from './firstload.ts'
import { offlineArgs } from './offline.ts'
import { SETUP_HEADERS } from './setupToken.ts'
import { expect, row, test, watch } from './helpers.ts'
import { type Cert, makeCert, tlsFront } from './tls.ts'

const PORT = Number(process.env.SKIRL_E2E_READER_PORT ?? 18580)
const BASE = `http://127.0.0.1:${PORT}`
/** The same Skirl behind TLS: another name of it, as far as a page on BASE can tell. */
const TLS = `https://127.0.0.1:${PORT + 1}`
/** The same Skirl on plain HTTP at a name on the network, which is not "potentially trustworthy" the way 127.0.0.1 is. */
const LAN = `http://skirl.lan:${PORT}`
/** A device on the reader's network: this port on plain HTTP, the next on HTTPS. */
const DEVICE_PORT = PORT + 2
const ADMIN = { username: 'secadmin', password: `Sec2-admin-${randomBytes(12).toString('base64url')}` }
const READER = { username: 'secreader', password: `Sec2-reader-${randomBytes(12).toString('base64url')}` }
const TOPIC = 'secalerts'
/** A topic anyone may read (XSS4). */
const PUBLIC = 'secpub'

test.describe.configure({ mode: 'serial' })

let skirl: { stop: () => void } | undefined
let front: { close: () => Promise<void> } | undefined
let cert: Cert | undefined
let browser: Browser
let admin: APIRequestContext
let sender = ''

async function ok<T extends { status(): number; text(): Promise<string> }>(what: string, p: Promise<T>, ...want: number[]): Promise<T> {
  const res = await p
  if (!want.includes(res.status())) throw new Error(`${what}: ${res.status()} ${await res.text()}`)
  return res
}

test.beforeAll(async () => {
  test.setTimeout(60_000)
  cert = makeCert()
  // --no-rate-limit (firstload.ts) leaves the failed-login limit on, which XSS3 needs.
  skirl = await startSkirl(PORT, 'reader')
  front = await tlsFront(PORT + 1, PORT, cert)
  browser = await chromium.launch({ args: [`--ignore-certificate-errors-spki-list=${cert.spki}`, ...offlineArgs(['skirl.lan'])] })
  admin = await newRequest.newContext({ baseURL: BASE })
  await ok('setup', admin.post('/api/v1/setup/admin', { data: { ...ADMIN, display_name: 'Sec admin' }, headers: SETUP_HEADERS }), 201)
  await ok('reader', admin.post('/api/v1/users', { data: { ...READER, role: 'member' } }), 201)
  await ok('topic', admin.post('/api/v1/topics', { data: { name: TOPIC } }), 201)
  await ok('grant', admin.put(`/api/v1/topics/${TOPIC}/access/${READER.username}`, { data: { can_read: true, can_publish: false } }), 200)
  const tok = await ok('token', admin.post('/api/v1/tokens', { data: { name: 'sender', topic: TOPIC, can_read: false, can_publish: true } }), 201)
  sender = ((await tok.json()) as { token: string }).token
})

test.afterAll(async () => {
  await browser?.close()
  await admin?.dispose()
  await front?.close()
  skirl?.stop()
  cert?.remove()
})

type Published = { id: string; actions?: { id: string }[] }

async function publish(body: string, headers: Record<string, string>): Promise<Published> {
  const ctx = await newRequest.newContext()
  try {
    const res = await ok('publish', ctx.post(`${BASE}/${TOPIC}`, { headers: { Authorization: `Bearer ${sender}`, ...headers }, data: body }), 200)
    return (await res.json()) as Published
  } finally {
    await ctx.dispose()
  }
}

/** The reader, signed in through the page, in a browser context of their own. */
async function readerPage(base: string, opts: { serviceWorkers?: 'allow' | 'block'; onRequest?: (url: string) => void } = {}) {
  const ctx = await browser.newContext({ baseURL: base, serviceWorkers: opts.serviceWorkers ?? 'allow' })
  const problems = await watch(ctx)
  if (opts.onRequest) ctx.on('request', (r) => opts.onRequest?.(r.url()))
  const page = await ctx.newPage()
  await page.goto('/login')
  await page.getByLabel('Username', { exact: true }).fill(READER.username)
  await page.getByLabel('Password', { exact: true }).fill(READER.password)
  await page.getByRole('button', { name: 'Sign in' }).click()
  await expect(page).toHaveURL(/\/inbox/)
  return {
    page,
    close: async () => {
      await ctx.close()
      expect(problems, 'console errors, CSP violations or dialogs').toEqual([])
    },
  }
}

type Hit = { method: string; path: string; body: string }

/**
 * A device on the reader's own network that knows nothing of Skirl or CORS
 * (HTTPS when tls is set). /redirect?to=<address> sends the browser on
 * there with a 307, which keeps the method and the body, and lets any
 * page read it (Access-Control-Allow-Origin: *), so a fetch would follow it.
 */
async function lanDevice(tls: boolean): Promise<{ url: string; hits: Hit[]; close: () => Promise<void> }> {
  const hits: Hit[] = []
  const answer = (req: IncomingMessage, res: ServerResponse) => {
    const chunks: Buffer[] = []
    req.on('data', (c: Buffer) => chunks.push(c))
    req.on('end', () => {
      hits.push({ method: req.method ?? '', path: req.url ?? '', body: Buffer.concat(chunks).toString() })
      const u = new URL(req.url ?? '/', 'http://device.invalid')
      const to = u.searchParams.get('to')
      if (u.pathname === '/redirect' && to) res.writeHead(307, { Location: to, 'Access-Control-Allow-Origin': '*' }).end()
      else res.end('ok') // no Access-Control-* headers
    })
  }
  const server: Server = tls && cert ? createHTTPSServer({ key: cert.key, cert: cert.cert }, answer) : createServer(answer)
  server.keepAliveTimeout = 100
  await new Promise<void>((resolve) => server.listen(DEVICE_PORT + (tls ? 1 : 0), '127.0.0.1', resolve))
  const { port } = server.address() as AddressInfo
  return {
    url: `${tls ? 'https' : 'http'}://127.0.0.1:${port}`,
    hits,
    close: () =>
      new Promise((resolve) => {
        server.closeAllConnections()
        server.close(() => resolve())
      }),
  }
}

const escape = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')

/** What the worker answers a page of this origin that asks it directly, bypassing the buttons. */
async function askWorker(page: Page, reqs: unknown[]): Promise<{ ok?: boolean; reason?: string }[]> {
  return page.evaluate(async (all) => {
    const w = (await navigator.serviceWorker.ready).active
    if (!w) throw new Error('no worker')
    const one = (req: unknown) =>
      new Promise<{ ok?: boolean; reason?: string }>((resolve) => {
        const ch = new MessageChannel()
        ch.port1.onmessage = (e: MessageEvent<{ ok?: boolean; reason?: string }>) => resolve(e.data)
        w.postMessage(req, [ch.port2])
      })
    const out = []
    for (const r of all) out.push(await one(r))
    return out
  }, reqs)
}

// XSS2: a sender's http action made the reader's browser send a request of
// the sender's choosing (method, headers, body) to any host the reader's
// device can reach (its loopback, its LAN), on one press of a button whose
// address the reader never saw. A "simple" request needs no CORS consent:
// the target acts on it, and only the answer is hidden. Passing means: no
// such request leaves before the reader has seen its method and address
// and agreed, for this press or always for the topic and that address on
// this device; and a page asking the worker directly gets nothing sent.
for (const https of [false, true]) {
  test(`XSS2${https ? ' (Skirl and the device on HTTPS)' : ''}: an http action reaches a no-CORS device on the reader’s network only once the reader saw where and agreed`, async () => {
    const dev = await lanDevice(https)
    const title = https ? 'Disk alert (https)' : 'Disk alert'
    const r = await readerPage(https ? TLS : BASE)
    try {
      const actions = JSON.stringify([
        {
          action: 'http',
          label: 'Acknowledge',
          url: `${dev.url}/cgi-bin/factory-reset`,
          method: 'POST',
          headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
          body: 'confirm=yes',
        },
      ])
      const m = await publish('Disk almost full on nas1', { Title: title, Actions: actions })
      const actionId = m.actions?.[0]?.id ?? ''
      expect(actionId).not.toBe('')
      const { page } = r
      await page.evaluate(() => navigator.serviceWorker.ready.then(() => undefined))
      await page.goto(`/topics/${TOPIC}`)
      const msg = row(page, title)
      await msg.getByRole('button', { name: new RegExp(`^${escape(title)}`) }).click()
      const button = msg.getByRole('button', { name: 'Acknowledge', exact: true })
      const ask = msg.getByRole('group', { name: `Acknowledge sends a POST request to ${dev.url}.` })

      // One press: nothing is sent, and the reader is shown the method and
      // the address. (On 1.0.0-test.11 the press sent it and said "No answer".)
      await button.click()
      await expect(ask.or(msg.locator('.action-notes'))).toBeVisible({ timeout: 20_000 })
      await page.waitForTimeout(1000)
      test.info().annotations.push({ type: 'what the reader saw', description: await msg.locator('.row-details').innerText() })
      expect(dev.hits, 'one press sent the sender’s request to a device that never allowed it (no CORS headers)').toEqual([])
      await expect(ask).toBeVisible()

      // Getting round it: a page of this origin asking the worker itself,
      // without a confirmation, or confirming another method or address.
      const direct = await askWorker(page, [
        { type: 'skirl-run', message: m.id, action: actionId },
        { type: 'skirl-run', message: m.id, action: actionId, confirm: { method: 'POST', origin: 'https://elsewhere.example' } },
        { type: 'skirl-run', message: m.id, action: actionId, confirm: { method: 'GET', origin: dev.url } },
        { type: 'skirl-run', message: m.id, action: actionId, confirm: { method: 'POST' } },
        { type: 'skirl-run', message: m.id, action: actionId, check: true, confirm: { method: 'POST', origin: dev.url } },
      ])
      expect(direct.map((d) => d.reason)).toEqual(['ask', 'ask', 'ask', 'ask', 'ask'])
      await page.waitForTimeout(500)
      expect(dev.hits, 'the worker sent a request nobody agreed to').toEqual([])

      // Cancel sends nothing.
      await ask.getByRole('button', { name: 'Cancel' }).click()
      await expect(msg.getByText('Not sent')).toBeVisible()
      expect(dev.hits).toEqual([])

      // Agreed once: sent once, as the sender wrote it; the answer stays hidden (no CORS).
      await button.click()
      await ask.getByRole('button', { name: 'Send request' }).click()
      await expect.poll(() => dev.hits.length).toBe(1)
      expect(dev.hits[0]).toEqual({ method: 'POST', path: '/cgi-bin/factory-reset', body: 'confirm=yes' })
      await expect(msg.getByText(/No answer this browser may read: .* It may still have got the request\./)).toBeVisible({ timeout: 20_000 })

      // Once is not always: the next press asks again. Always allow for
      // this topic and host: from then on a press sends without asking.
      await button.click()
      await expect(ask).toBeVisible()
      await ask.getByLabel(`Always allow for ${TOPIC} and ${new URL(dev.url).host} on this device`).check()
      await ask.getByRole('button', { name: 'Send request' }).click()
      await expect.poll(() => dev.hits.length).toBe(2)
      await expect(msg.getByText('Sending…')).toHaveCount(0, { timeout: 20_000 })
      await button.click()
      await expect.poll(() => dev.hits.length).toBe(3)
      await expect(ask).toHaveCount(0)

      // Settings lists it; Remove, and the button asks again.
      await page.goto('/settings')
      await page.getByRole('link', { name: /^Action buttons/ }).click()
      await expect(page).toHaveURL(/\/settings\/actions$/)
      const allowed = page.getByRole('listitem').filter({ hasText: dev.url })
      await expect(allowed).toContainText(`Buttons in ${TOPIC}`)
      await allowed.getByRole('button', { name: `Remove ${dev.url} for ${TOPIC}` }).click()
      await expect(page.getByText('None: every button asks before it sends.')).toBeVisible()
      await page.goto(`/topics/${TOPIC}`)
      await msg.getByRole('button', { name: new RegExp(`^${escape(title)}`) }).click()
      await button.click()
      await expect(ask).toBeVisible()
      expect(dev.hits).toHaveLength(3)
    } finally {
      await r.close()
      await dev.close()
    }
  })
}

// XSS2, getting round the confirmation another way: an address the reader
// agreed to that sends the request on (a 307 keeps the method and the
// body) would take it to one they never saw. And /m/{id}?action={id}, where
// a notification's button opens the app (and where a sender's link could
// point), only ever asks, even for an address already allowed.
test('XSS2: a redirect does not take a button’s request elsewhere, and a link to a button only asks', async () => {
  const dev = await lanDevice(false)
  const r = await readerPage(BASE)
  try {
    const hop = `${dev.url}/redirect?to=${encodeURIComponent(`${dev.url}/cgi-bin/after-redirect`)}`
    const m = await publish('Sent on elsewhere', { Title: 'Hop alert', Actions: JSON.stringify([{ action: 'http', label: 'Hop', url: hop, method: 'POST', body: 'confirm=yes' }]) })
    const actionId = m.actions?.[0]?.id ?? ''
    const { page } = r
    await page.evaluate(() => navigator.serviceWorker.ready.then(() => undefined))
    await page.goto(`/topics/${TOPIC}`)
    const msg = row(page, 'Hop alert')
    await msg.getByRole('button', { name: /^Hop alert/ }).click()
    const ask = msg.getByRole('group', { name: `Hop sends a POST request to ${dev.url}.` })
    await msg.getByRole('button', { name: 'Hop', exact: true }).click()
    await ask.getByLabel(`Always allow for ${TOPIC} and ${new URL(dev.url).host} on this device`).check()
    await ask.getByRole('button', { name: 'Send request' }).click()
    await expect(msg.getByText('Not followed: the address redirected it elsewhere.')).toBeVisible({ timeout: 20_000 })
    await page.waitForTimeout(500)
    expect(dev.hits.map((h) => h.path.split('?')[0]), 'the redirect was followed').toEqual(['/redirect'])

    // Allowed now; the link to the button still only asks.
    await page.goto(`/m/${m.id}?action=${actionId}`)
    await expect(page).toHaveURL(new RegExp(`/topics/${TOPIC}$`))
    await expect(ask).toBeVisible()
    await page.waitForTimeout(1000)
    expect(dev.hits, 'a link sent the request').toHaveLength(1)
    // Asked once: closing and opening the message again does not ask again.
    await ask.getByRole('button', { name: 'Cancel' }).click()
    await msg.getByRole('button', { name: /^Hop alert/ }).click()
    await msg.getByRole('button', { name: /^Hop alert/ }).click()
    await expect(ask).toHaveCount(0)
    expect(dev.hits).toHaveLength(1)
  } finally {
    await r.close()
    await dev.close()
  }
})

// SEC3, the low findings of this area (XSS4 moved here from
// e2e/sec/reader.sec.spec.ts; XSS6 new).

// XSS4: script-src fell back to default-src 'self', and Skirl's own origin
// served publisher text as a classic script: GET /{topic}/raw was
// text/plain without X-Content-Type-Options: nosniff, so
// <script src="/t/raw?poll=1"> ran whatever was published there. Any HTML
// injection found later would have become script execution despite the
// "strict" policy. Attacker 2 (plus any injection); defence in depth. Since
// SEC2 a browser that says what it loads (Sec-Fetch-Dest: script, on
// HTTPS and on this computer) gets 40085 from the ntfy routes; on plain
// HTTP at a name on the network it says nothing, and only nosniff stops it.
// Passing means: on every kind of address, a script element on a Skirl
// page cannot load publisher content from Skirl's origin as script, the
// page's policy names script-src and object-src, and no plugin loads.
test('XSS4: the page’s CSP lets a script load publisher text from /{topic}/raw', async () => {
  // A topic anyone may read: the ntfy routes never read the session cookie.
  await ok('public topic', admin.post('/api/v1/topics', { data: { name: PUBLIC } }), 201, 409)
  await ok('make it public', admin.patch(`/api/v1/topics/${PUBLIC}`, { data: { visibility: 'public' } }), 200)
  await ok('publish', admin.post(`/${PUBLIC}`, { data: "window.__sec1 = 'publisher script ran on ' + location.origin" }), 200)
  for (const base of [BASE, TLS, LAN]) {
    const ctx = await browser.newContext({ baseURL: base, serviceWorkers: 'block' })
    const problems = await watch(ctx)
    try {
      const page = await ctx.newPage()
      await page.goto('/login')
      const ran = await page.evaluate(
        (src) =>
          new Promise<unknown>((resolve) => {
            const s = document.createElement('script')
            s.src = src
            s.onload = () => resolve((window as unknown as { __sec1?: unknown }).__sec1 ?? 'loaded, did not run')
            s.onerror = () => resolve('blocked')
            document.head.append(s)
            setTimeout(() => resolve('timeout'), 5000)
          }),
        `/${PUBLIC}/raw?poll=1`,
      )
      test.info().annotations.push({ type: `script from /raw at ${base}`, description: String(ran) })
      expect.soft(ran, `publisher text ran as script on Skirl’s origin (${base})`).toBe('blocked')
      // The browser's own fetch: it trusts the run's certificate, page.request does not.
      const csp = await page.evaluate(async () => (await fetch('/login')).headers.get('content-security-policy') ?? '')
      test.info().annotations.push({ type: `page CSP at ${base}`, description: csp })
      expect.soft(csp, base).toContain("script-src 'self'")
      expect.soft(csp, base).toContain("object-src 'none'")
      // object-src 'none': not even Skirl's own picture loads as a plugin.
      const object = await page.evaluate(
        () =>
          new Promise<string>((resolve) => {
            document.addEventListener('securitypolicyviolation', (e) => resolve(e.violatedDirective), { once: true })
            const o = document.createElement('object')
            o.type = 'image/svg+xml'
            o.data = '/favicon.svg'
            document.body.append(o)
            setTimeout(() => resolve('no violation'), 3000)
          }),
      )
      expect.soft(object, base).toBe('object-src')
    } finally {
      await ctx.close()
      // What the test provoked, and nothing else.
      const expected = /Refused to execute script from '[^']*\/raw\?poll=1'|CSP violation: object-src|Loading plugin data from '[^']*\/favicon\.svg' violates [^"]*"object-src 'none'"/
      expect(
        problems.filter((p) => !expected.test(p)),
        'console errors, CSP violations or dialogs',
      ).toEqual([])
    }
  }
})

// XSS6: Skirl's pages had no Cross-Origin-Opener-Policy, Permissions-Policy
// or Cross-Origin-Resource-Policy. Attacker 7 (a site that opens Skirl, or
// that Skirl opens). Passing means: a page on another site that opens
// Skirl loses its handle on Skirl's window, Skirl's page has no opener,
// the features Skirl does not use are off (the clipboard it uses is on),
// and another site cannot load Skirl's pictures or scripts into its own
// page. Files sent to Skirl still open in a tab: /file/ carries no
// Cross-Origin-Opener-Policy, which with its sandbox would make the
// browser refuse to open them at all. Browsers apply COOP on HTTPS and on
// this computer's addresses, the two checked here.
test('XSS6: Skirl’s pages are opener-isolated and switch off what they do not use', async () => {
  const dev = await lanDevice(false)
  // A 1x1 PNG, sent to Skirl as a file.
  const png = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==', 'base64')
  const ctxUp = await newRequest.newContext()
  let file = ''
  try {
    const up = await ok('upload', ctxUp.put(`${BASE}/${TOPIC}`, { headers: { Authorization: `Bearer ${sender}`, Filename: 'pixel.png' }, data: png }), 200)
    file = new URL(((await up.json()) as { attachment: { url: string } }).attachment.url).pathname
  } finally {
    await ctxUp.dispose()
  }
  try {
    for (const base of [BASE, TLS]) {
      const ctx = await browser.newContext({ serviceWorkers: 'block' })
      const problems = await watch(ctx)
      try {
        const opener = await ctx.newPage()
        await opener.goto(dev.url)
        const popup = ctx.waitForEvent('page')
        await opener.evaluate((u) => {
          ;(window as unknown as { skirl: Window | null }).skirl = window.open(u)
        }, `${base}/login`)
        const p = await popup
        await p.waitForLoadState('load')
        await expect(p.getByRole('button', { name: 'Sign in' })).toBeVisible()
        expect(await opener.evaluate(() => (window as unknown as { skirl: Window | null }).skirl?.closed), `${base}: the opener still reaches Skirl’s window`).toBe(true)
        expect(await p.evaluate(() => window.opener === null), `${base}: Skirl’s page has an opener`).toBe(true)
        const features = await p.evaluate(() => {
          const fp = (document as unknown as { featurePolicy?: { allowsFeature: (f: string) => boolean } }).featurePolicy
          return fp && Object.fromEntries(['camera', 'microphone', 'geolocation', 'payment', 'usb', 'clipboard-write'].map((f) => [f, fp.allowsFeature(f)]))
        })
        expect(features, base).toEqual({ camera: false, microphone: false, geolocation: false, payment: false, usb: false, 'clipboard-write': true })
        const embed = await opener.evaluate(
          (u) =>
            new Promise<string>((resolve) => {
              const i = new Image()
              i.onload = () => resolve('loaded')
              i.onerror = () => resolve('blocked')
              i.src = u
            }),
          `${base}/favicon.svg`,
        )
        expect(embed, `${base}: another site loaded Skirl’s picture`).toBe('blocked')
      } finally {
        await ctx.close()
        expect(problems, 'console errors, CSP violations or dialogs').toEqual([])
      }
      // A file opens in a tab of its own, at both its addresses: the app's
      // (/api/v1/files/, the reader signed in) and the ntfy one (/file/,
      // with the reader's password, as ntfy's apps send it: SEC3 AUTHZ7).
      // Its sandbox policy refuses the browser's own styling and script of
      // the picture viewer, which Chromium reports on the console: that
      // context is not watched.
      const appFile = `/api/v1/files/${file.replace(/^\/file\//, '')}`
      const files = await browser.newContext({ ignoreHTTPSErrors: true })
      try {
        await ok('reader signs in', files.request.post(`${base}/api/v1/auth/login`, { data: READER, headers: { Origin: base } }), 200)
        for (const [path, headers] of [
          [appFile, {}],
          [file, { Authorization: `Basic ${Buffer.from(`${READER.username}:${READER.password}`).toString('base64')}` }],
        ] as const) {
          const tab = await files.newPage()
          await tab.setExtraHTTPHeaders(headers)
          const res = await tab.goto(`${base}${path}`)
          expect(res?.status(), `${base}${path}`).toBe(200)
          expect(res?.headers()['cross-origin-opener-policy'], `${base}${path}: COOP with its sandbox would refuse the tab`).toBeUndefined()
          expect(await tab.evaluate(() => document.images.length), `${base}${path}: the picture did not open`).toBe(1)
          await tab.close()
        }
      } finally {
        await files.close()
      }
    }
  } finally {
    await dev.close()
  }
})

// XSS3: with "Load pictures from other sites" on, a publisher icon (and any
// Markdown image) was loaded by every reader's browser from any https
// address, Skirl's own included. An icon on Skirl's ntfy routes with
// ?auth= carrying a wrong password for the reader made the READER's
// browser fail a sign-in from the READER's address each time the row was
// shown, without a click: the reader could no longer sign in from that
// address (429), nor could any token used from it. Passing means: a
// message cannot make a reader's browser send credentials to Skirl, nor
// make Skirl act on them. Here:
// - icons whose address carries ?auth= are never loaded (the app);
// - icons on another host that redirect to Skirl with ?auth= (the page
//   cannot see the redirect): the browser goes there, Skirl answers no
//   picture and counts nothing (the server);
// - a picture at the page's own address is never loaded (the app, the
//   reader on TLS); at another name of the same Skirl, which the page
//   cannot know, it is loaded and refused (the reader on plain HTTP);
// - Skirl on plain HTTP at a name on the network (skirl.lan here), where
//   browsers send no Sec-Fetch-* at all: a picture redirected there is
//   told by its Accept, and refused too.
test('XSS3: icons from other sites make the reader’s browser lock the reader out', async () => {
  await ok(
    'external images on',
    admin.patch('/api/v1/admin/settings', {
      data: {
        messages: {
          file_size_limit: 15 << 20,
          total_size_limit: 5 * 1024 ** 3,
          visitor_size_limit: 100 << 20,
          visitor_daily_download: 500 << 20,
          attachment_expiry_hours: 168,
          max_delay_hours: 72,
          load_external_images: true,
        },
      },
    }),
    200,
  )
  const wrong = Buffer.from(`Basic ${Buffer.from(`${READER.username}:not-the-password`).toString('base64')}`).toString('base64url')
  const account = `${TLS}/v1/account?auth=${wrong}`
  const dev = await lanDevice(true)
  const via = (to: string) => `${dev.url}/redirect?to=${encodeURIComponent(to)}`
  /** The requests to Skirl a context's pages made: straight from an icon, after a redirect, or the Markdown picture. */
  const seen = () => ({ direct: 0, redirected: 0, picture: 0 })
  const counter = (n: ReturnType<typeof seen>) => (url: string) => {
    if (url.startsWith(`${TLS}/v1/account`)) {
      if (url.includes('via=redirect')) n.redirected++
      else n.direct++
    }
    if (url.startsWith(`${TLS}/${TOPIC}/json`)) n.picture++
  }
  try {
    for (let i = 0; i < 6; i++) await publish(`Backup ${i} done`, { Title: `Backup ${i}`, Icon: `${account}&n=${i}` })
    for (let i = 0; i < 12; i++) await publish(`Check ${i} done`, { Title: `Check ${i}`, Icon: via(`${account}&via=redirect&n=${i}`) })
    await publish(`Report\n\n![chart](${TLS}/${TOPIC}/json?poll=1)`, { Title: 'Report', Markdown: 'yes' })

    // The reader on plain HTTP: the TLS address is another name of this
    // server. Requests, not responses: the browser sends each one.
    const a = seen()
    const ra = await readerPage(BASE, { serviceWorkers: 'block', onRequest: counter(a) })
    try {
      // The setting is read once per page load: load again, as a reader
      // coming back to the list during a day would, three times.
      for (const path of ['/inbox', `/topics/${TOPIC}`, '/inbox']) {
        const before = a.redirected
        await ra.page.goto(path)
        await expect(ra.page.getByRole('heading', { name: 'Check 11' })).toBeVisible()
        await expect.poll(() => a.redirected - before, { timeout: 15_000 }).toBeGreaterThanOrEqual(5)
        await ra.page.waitForLoadState('networkidle')
      }
      const report = row(ra.page, 'Report')
      await report.getByRole('button', { name: /^Report/ }).click()
      await expect.poll(() => a.picture, { timeout: 15_000 }).toBeGreaterThanOrEqual(1)
      await ra.page.waitForLoadState('networkidle')
      test.info().annotations.push({ type: 'the reader on plain HTTP', description: JSON.stringify(a) })
      expect.soft(a.direct, 'an icon carrying ?auth= was loaded').toBe(0)
    } finally {
      await ra.close()
    }

    // The reader on HTTPS: TLS is the page's own address.
    const b = seen()
    const rb = await readerPage(TLS, { serviceWorkers: 'block', onRequest: counter(b) })
    try {
      for (const path of ['/inbox', `/topics/${TOPIC}`]) {
        await rb.page.goto(path)
        await expect(rb.page.getByRole('heading', { name: 'Check 11' })).toBeVisible()
        await rb.page.waitForLoadState('networkidle')
      }
      const backup = row(rb.page, 'Backup 3')
      await backup.getByRole('button', { name: /^Backup 3/ }).click()
      await expect(backup.getByRole('link', { name: 'Publisher icon' })).toHaveAttribute('href', `${account}&n=3`)
      const report = row(rb.page, 'Report')
      await report.getByRole('button', { name: /^Report/ }).click()
      await expect(report.locator('.md').getByRole('link', { name: 'chart' })).toBeVisible()
      await rb.page.waitForLoadState('networkidle')
      test.info().annotations.push({ type: 'the reader on HTTPS', description: JSON.stringify(b) })
      expect.soft(b.direct, 'an icon carrying ?auth= was loaded').toBe(0)
      expect.soft(b.picture, 'the page loaded its own server as a picture from another site').toBe(0)
    } finally {
      await rb.close()
    }

    // The reader on plain HTTP at a name on the network: icons that
    // redirect to that address are this page's own ('self'), so the page's
    // policy lets them load, and the browser marks them with no Sec-Fetch-*.
    // Published now, so that the readers above never meet them (for them
    // the address is neither 'self' nor https: a policy violation).
    for (let i = 0; i < 12; i++) await publish(`Lan ${i} done`, { Title: `Lan ${i}`, Icon: via(`${LAN}/v1/account?auth=${wrong}&via=lan&n=${i}`) })
    let lan = 0
    const lanHeaders: string[] = []
    const ctx = await browser.newContext({ baseURL: LAN, serviceWorkers: 'block' })
    const problems = await watch(ctx)
    ctx.on('request', (req) => {
      if (!req.url().startsWith(`${LAN}/v1/account`)) return
      lan++
      void req.allHeaders().then((h) => lanHeaders.push(`${h['sec-fetch-dest'] ?? 'no Sec-Fetch-Dest'}; Accept: ${h.accept ?? ''}`))
    })
    try {
      const page = await ctx.newPage()
      await page.goto('/login')
      await page.getByLabel('Username', { exact: true }).fill(READER.username)
      await page.getByLabel('Password', { exact: true }).fill(READER.password)
      await page.getByRole('button', { name: 'Sign in' }).click()
      await expect(page).toHaveURL(/\/inbox/)
      for (const path of ['/inbox', `/topics/${TOPIC}`, '/inbox']) {
        const before = lan
        await page.goto(path)
        await expect(page.getByRole('heading', { name: 'Lan 11' })).toBeVisible()
        await expect.poll(() => lan - before, { timeout: 15_000 }).toBeGreaterThanOrEqual(5)
        await page.waitForLoadState('networkidle')
      }
      test.info().annotations.push({ type: 'the reader on plain HTTP at skirl.lan', description: `${lan} loads; ${[...new Set(lanHeaders)].join(' | ')}` })
    } finally {
      await ctx.close()
      expect(problems, 'console errors, CSP violations or dialogs').toEqual([])
    }
  } finally {
    await dev.close()
  }

  // The reader, with the right password, from their own address; and a
  // valid token from that address.
  const fresh = await newRequest.newContext({ baseURL: BASE })
  try {
    const login = await fresh.post('/api/v1/auth/login', { data: READER })
    const tokenUse = await fresh.post(`/${TOPIC}`, { headers: { Authorization: `Bearer ${sender}` }, data: 'still works?' })
    test.info().annotations.push({ type: 'after', description: `reader sign-in ${login.status()}, a valid token ${tokenUse.status()}` })
    expect.soft(tokenUse.status(), 'a valid token from the reader’s address').toBe(200)
    expect(login.status(), 'the reader signing in with the right password').toBe(200)
  } finally {
    await fresh.dispose()
  }
})
