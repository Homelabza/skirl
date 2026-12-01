// SPDX-License-Identifier: AGPL-3.0-only

// Web push end to end, in Chromium (docs/specs/M4.md, section 8).
//
// Stubbed: the push subscription (Playwright's Chromium cannot reach a
// real push service) and the push service itself (e2e/fakepush.ts). The
// server, its encryption, VAPID and delivery log, the service worker, the
// notification and the receipt are the real ones. Clicking a notification
// is asked of the worker by message, as a headless browser shows none; the
// worker may then message an open app window but not open a new one.
import { mkdtempSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { randomBytes } from 'node:crypto'
import { type BrowserContext, chromium, type Page } from '@playwright/test'
import { alikeProblems } from './alikeChecks.ts'
import { UNBLOCK, type Where } from '../src/push/state.ts'
import { FakePushService, stubSubscription, workerDelivery } from './fakepush.ts'
import { offlineArgs } from './offline.ts'
import { deliveryStates, receiptOf, shownTitles, tagOf } from './pushSteps.ts'
import { ADMIN, axe, BASE, createToken, curlPublish, expect, row, signIn, startEndpoint, test, watch } from './helpers.ts'

const MEMBER = { username: 'piper', password: randomBytes(18).toString('base64url') }
const fake = new FakePushService(Number(process.env.SKIRL_E2E_PUSH_PORT ?? 18491))

test.describe.configure({ mode: 'serial' })

let token = ''

test.beforeAll(async ({ browser }) => {
  await fake.start()
  const ctx = await browser.newContext()
  const page = await ctx.newPage()
  await signIn(page, ADMIN)
  expect((await page.request.post('/api/v1/users', { data: { username: MEMBER.username, password: MEMBER.password } })).status()).toBe(201)
  await ctx.close()
  const mctx = await browser.newContext()
  const mp = await mctx.newPage()
  await signIn(mp, MEMBER)
  token = await createToken(mp.request, 'push tests')
  await curlPublish(token, 'pager', 'creates the topic', { Title: 'First' })
  await mctx.close()
})

test.afterAll(async () => {
  await fake.stop()
})

test('the worker is registered and Chromium finds the app installable', async () => {
  const dir = mkdtempSync(join(tmpdir(), 'skirl-e2e-profile-'))
  // A persistent profile: in an incognito-like context Chromium says no.
  const ctx = await chromium.launchPersistentContext(dir, { channel: 'chromium', baseURL: BASE, args: offlineArgs() })
  try {
    const page = ctx.pages()[0] ?? (await ctx.newPage())
    await page.goto('/login')
    const script = await page.evaluate(async () => (await navigator.serviceWorker.ready).active?.scriptURL)
    expect(script).toBe(`${BASE}/sw.js`)
    const cdp = await ctx.newCDPSession(page)
    const manifest = (await cdp.send('Page.getAppManifest')) as { errors: unknown[]; url: string }
    expect(manifest.url).toBe(`${BASE}/manifest.webmanifest`)
    expect(manifest.errors).toEqual([])
    const { installabilityErrors } = (await cdp.send('Page.getInstallabilityErrors')) as { installabilityErrors: unknown[] }
    expect(installabilityErrors).toEqual([])
  } finally {
    await ctx.close()
    rmSync(dir, { recursive: true, force: true })
  }
})

async function settingsFor(ctx: BrowserContext): Promise<Page> {
  const page = await ctx.newPage()
  await signIn(page, MEMBER)
  await page.goto('/settings/notifications')
  return page
}

test('the Settings card follows the permission: default, denied, granted', async ({ browser }) => {
  const ask = await browser.newContext()
  const problems = await watch(ask)
  let page = await settingsFor(ask)
  await expect(page.getByRole('button', { name: 'Allow notifications' })).toBeVisible()
  await expect(page.getByRole('heading', { name: 'Get alerts on this device.' })).toBeVisible()
  // The card's heading is never larger than the page's title, at every
  // desktop width (the polish list before 1.0.0; the layout project's
  // Chromium has no Push API, so never shows this state): e2e/alikeChecks.ts.
  for (const width of [1280, 1440, 1920]) {
    await page.setViewportSize({ width, height: 900 })
    expect(await page.evaluate(alikeProblems), `${width} px`).toEqual([])
  }
  // Sidebar status and the inbox banner point to the card.
  await expect(page.getByRole('link', { name: /Notifications are off/ })).toBeVisible()

  const cdp = await ask.newCDPSession(page)
  const { targetInfo } = (await cdp.send('Target.getTargetInfo')) as { targetInfo: { browserContextId: string } }
  await cdp.send('Browser.setPermission', {
    permission: { name: 'notifications' },
    setting: 'denied',
    origin: BASE,
    browserContextId: targetInfo.browserContextId,
  })
  await page.reload()
  await expect(page.getByRole('heading', { name: 'Notifications are blocked for this site.' })).toBeVisible()
  await expect(page.getByText(/Site settings, set Notifications to Allow/)).toBeVisible()
  await ask.close()

  const granted = await browser.newContext({ permissions: ['notifications'] })
  problems.push(...(await watch(granted)))
  page = await settingsFor(granted)
  // Allowed, but this browser has no subscription: one tap turns it on.
  await expect(page.getByRole('button', { name: 'Turn on notifications' })).toBeVisible()
  await granted.close()
  expect(problems).toEqual([])
})

// An installed app, as display-mode: standalone says it (the Dock app, the
// Home Screen app and Chrome's installed app all do).
function standaloneDisplay() {
  const real = window.matchMedia.bind(window)
  window.matchMedia = (q: string) => {
    const m = real(q)
    if (!q.includes('display-mode: standalone')) return m
    return Object.defineProperties(Object.create(m) as MediaQueryList, { matches: { value: true }, media: { value: q } })
  }
}

// docs/specs/RC4.md, section 7: blocked, the card says where to allow them
// again for where Skirl runs, told apart by the user agent and the display
// mode as on the real ones (web/src/push/state.ts, UNBLOCK). The Dock app
// has its own setting in System Settings, not Safari's website settings.
const RUNS_IN: [Where, string, boolean][] = [
  ['dock-app', 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/27.0 Safari/605.1.15', true],
  ['safari-tab', 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/27.0 Safari/605.1.15', false],
  ['chrome-app', 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/158.0.0.0 Safari/537.36', true],
]

test('blocked, the card says where to allow them again, where Skirl runs', async ({ browser }) => {
  for (const [where, userAgent, standalone] of RUNS_IN) {
    const ctx = await browser.newContext({ userAgent })
    if (standalone) await ctx.addInitScript(standaloneDisplay)
    const problems = await watch(ctx)
    const page = await settingsFor(ctx)
    const cdp = await ctx.newCDPSession(page)
    const { targetInfo } = (await cdp.send('Target.getTargetInfo')) as { targetInfo: { browserContextId: string } }
    await cdp.send('Browser.setPermission', { permission: { name: 'notifications' }, setting: 'denied', origin: BASE, browserContextId: targetInfo.browserContextId })
    await page.reload()
    const card = page.locator('#notifications')
    await expect(card.getByRole('heading', { name: 'Notifications are blocked for this site.' }), where).toBeVisible()
    await expect(card.getByText(UNBLOCK[where].steps, { exact: true }), where).toBeVisible()
    expect(problems, where).toEqual([])
    await ctx.close()
  }
})

const IPHONE =
  'Mozilla/5.0 (iPhone; CPU iPhone OS 26_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.0 Mobile/15E148 Safari/604.1'

// The phone screens of mockups phone-allow-* and phone-install-*, at 390
// wide in both themes, with the accessibility pass. (Here, not in the
// visual project: the headless shell always reports permission denied.)
for (const theme of ['dark', 'light'] as const) {
  test(`phone screens for notifications, ${theme}`, async ({ browser }) => {
    for (const [name, ua, heading] of [
      ['allow', undefined, 'Get alerts on this device.'],
      ['install', IPHONE, 'Put this on your Home Screen.'],
    ] as const) {
      const ctx = await browser.newContext({ viewport: { width: 390, height: 844 }, colorScheme: theme, userAgent: ua, hasTouch: true })
      await ctx.addInitScript((t) => {
        try {
          localStorage.setItem('skirl.theme', t)
        } catch {
          /* not the app's document */
        }
      }, theme)
      const problems = await watch(ctx)
      const page = await settingsFor(ctx)
      await expect(page.getByRole('heading', { name: heading })).toBeVisible()
      expect(await page.evaluate(alikeProblems), `${name}, 390 px, ${theme}`).toEqual([])
      await page.mouse.move(0, 0)
      await page.getByRole('heading', { name: heading }).scrollIntoViewIfNeeded()
      await page.screenshot({ path: `e2e-results/screenshots/notify-${name}-390-${theme}.png` })
      await axe(page, `notifications ${name} (${theme})`)
      await ctx.close()
      expect(problems).toEqual([])
    }
  })
}


test.describe('with notifications on', () => {
  let ctx: BrowserContext
  let page: Page
  let problems: string[]
  /** What the worker posted to the receipt routes (docs/specs/T5.md): url, body, Content-Type. */
  const posted: { url: string; body: unknown; type: string | undefined }[] = []
  /** The bodies posted to path, in order. */
  const bodies = (path: string) => posted.filter((p) => p.url === `${BASE}${path}`).map((p) => [p.body, p.type])

  test.beforeAll(async ({ browser }) => {
    ctx = await browser.newContext({ permissions: ['notifications'], viewport: { width: 1440, height: 960 } })
    ctx.on('request', (r) => {
      if (r.serviceWorker() && new URL(r.url()).pathname.startsWith('/api/v1/receipts/')) posted.push({ url: r.url(), body: r.postDataJSON(), type: r.headers()['content-type'] })
    })
    problems = await watch(ctx)
    const sub = fake.subscription('desk')
    await ctx.addInitScript(stubSubscription, { endpoint: sub.endpoint, p256dh: sub.p256dh, auth: sub.auth })
    page = await settingsFor(ctx)
    fake.deliver = await workerDelivery(await ctx.newCDPSession(page), BASE)
  })

  test.afterAll(async () => {
    await ctx.close()
    expect(problems).toEqual([])
  })

  test('turning on registers this device, sends a test, and the receipt confirms it', async () => {
    const before = fake.received.length
    await page.getByRole('button', { name: 'Turn on notifications' }).click()
    await expect(page.getByRole('heading', { name: 'This device is receiving.', exact: true })).toBeVisible()
    await expect(page.getByText('Last notification arrived just now.')).toBeVisible({ timeout: 10_000 })
    const pushed = fake.received[before]
    expect(pushed.payload).toMatchObject({ web_push: 8030, mutable: true, notification: { title: 'Test notification', mutable: true, data: { skirl: { v: 1, id: '' } } } })
    expect(pushed.payload).not.toHaveProperty('skirl')
    expect(pushed.headers['content-encoding']).toBe('aes128gcm')
    expect(String(pushed.headers.authorization)).toMatch(/^vapid t=.+, k=/)
    const shown = await page.evaluate(async () => (await (await navigator.serviceWorker.ready).getNotifications()).map((n) => n.title))
    expect(shown).toContain('Test notification')
    await expect(page.getByRole('link', { name: /This browser is receiving/ })).toBeVisible()
    await page.mouse.move(0, 0)
    await page.screenshot({ path: 'e2e-results/screenshots/settings-on-1440.png' })
    // Its own page lists the devices (docs/specs/T1a-ui.md, section 1).
    await page.goto('/settings/devices')
    await expect(page.getByRole('listitem').filter({ hasText: 'This device' })).toContainText('Receiving')
    await page.goto('/settings')
    await expect(page.getByRole('link', { name: /^Notifications/ })).toContainText('On in this browser')
    await page.goto('/settings/notifications')
    await expect(page.getByRole('heading', { name: 'This device is receiving.', exact: true })).toBeVisible()
  })

  test('a priority-5 message arrives, is confirmed, and clicking it opens the message', async () => {
    const before = fake.received.length
    const { id } = await curlPublish(token, 'pager', 'SMTP port 25 not responding', { Title: 'Mail server down', Priority: '5' })
    await expect.poll(() => fake.received.length).toBe(before + 1)
    // The tag is the topic, by its id, and the sequence (docs/specs/T4.md, item 2).
    const tag = tagOf(fake.received[before])
    expect(tag).toMatch(new RegExp(`^t\\d+:${id}$`))
    expect(fake.received[before].payload).toMatchObject({
      web_push: 8030,
      mutable: true,
      notification: { title: 'Mail server down', navigate: `${BASE}/m/${id}`, mutable: true, data: { skirl: { v: 1, id, topic: 'pager', priority: 5 } } },
    })
    expect(fake.received[before].headers.urgency).toBe('high')
    // The receipt is posted first, the notification shown beside it: wait
    // on the receipt, then find the notification (see shownTitles).
    await expect.poll(() => deliveryStates(page, id), { timeout: 15_000 }).toEqual(['received'])
    await expect.poll(() => shownTitles(page, tag), { timeout: 15_000 }).toEqual(['Mail server down'])
    // With the worker's build, the one dist/build.json says (docs/specs/T5.md).
    const { build } = (await (await page.request.get('/build.json')).json()) as { build: string }
    expect(build).toMatch(/^[a-z0-9]+$/)
    expect(bodies(`/api/v1/receipts/${receiptOf(fake.received[before])}`)).toEqual([[{ build }, 'application/json']])

    // Clicked with the app open: the worker tells this window to go there.
    await page.evaluate(async (tag) => (await navigator.serviceWorker.ready).active?.postMessage({ type: 'skirl-click', tag }), tag)
    await expect(page).toHaveURL(/\/topics\/pager$/)
    const r = row(page, 'Mail server down')
    await expect(r).toHaveClass(/is-expanded/)
    await expect(r.getByRole('listitem').filter({ hasText: 'received' })).toBeVisible()
  })

  // T6, the owner's report on 1.0.0-test.13: every priority-1 message to
  // Chrome failed with "push service refused: 400", as Skirl asked for
  // Urgency "very-low", which Chrome's push service refuses. The stand-in
  // refuses it as FCM does (fakepush.ts, fcmRefusal), so this failed then.
  test('a priority-1 message arrives too, asking for low urgency', async () => {
    const before = fake.received.length
    const refusedBefore = fake.refused.length
    const { id } = await curlPublish(token, 'pager', 'container nightly-backup started', { Title: 'Activity', Priority: '1' })
    await expect.poll(() => fake.received.length, { timeout: 15_000 }).toBe(before + 1)
    expect(fake.refused.slice(refusedBefore)).toEqual([])
    expect(fake.received[before].headers.urgency).toBe('low')
    expect(fake.received[before].payload).toMatchObject({ notification: { data: { skirl: { id, priority: 1 } } } })
    await expect.poll(() => deliveryStates(page, id), { timeout: 15_000 }).toEqual(['received'])
  })

  // docs/specs/T5.md, section 2: a step that fails is said to this server,
  // and stops nothing else. Here the badge, broken in the worker itself.
  test('a step that fails in the worker is reported to this server; the receipt and the notification still go', async () => {
    const worker = ctx.serviceWorkers()[0] ?? (await ctx.waitForEvent('serviceworker'))
    await worker.evaluate(() => {
      Object.defineProperty(navigator, 'setAppBadge', { configurable: true, value: () => Promise.reject(new TypeError('refused by the test')) })
    })
    try {
      const before = fake.received.length
      const { id } = await curlPublish(token, 'pager', 'the badge cannot be set', { Title: 'Badge broken', Priority: '4' })
      await expect.poll(() => fake.received.length).toBe(before + 1)
      await expect.poll(() => deliveryStates(page, id), { timeout: 15_000 }).toEqual(['received'])
      await expect.poll(() => shownTitles(page, tagOf(fake.received[before])), { timeout: 15_000 }).toEqual(['Badge broken'])
      const { build } = (await (await page.request.get('/build.json')).json()) as { build: string }
      await expect
        .poll(() => bodies(`/api/v1/receipts/${receiptOf(fake.received[before])}/failure`), { timeout: 15_000 })
        .toEqual([[{ build, step: 'badge', error: 'TypeError', message: 'refused by the test' }, 'application/json']])
    } finally {
      await worker.evaluate(() => {
        delete (navigator as { setAppBadge?: unknown }).setAppBadge
      })
    }
  })

  // docs/specs/M6b.md, section 5: up to two view or http buttons; an http
  // one is run by the worker, read from the server by its id. SEC2, XSS2:
  // only where the reader allowed its topic and address on this device;
  // otherwise the click sends nothing and opens the message, which asks.
  test('a notification http button is run by this browser once allowed, and its details stay out of the push', async () => {
    const end = await startEndpoint()
    const actions = `copy, Copy, 1; http, Open gate, ${end.url}/ok, headers.X-Token=gate-secret-9f2c, body=open; view, Camera, https://cam.example/`
    try {
      const before = fake.received.length
      const { id } = await curlPublish(token, 'pager', 'Someone rang', { Title: 'Gate bell', Actions: actions })
      await expect.poll(() => fake.received.length).toBe(before + 1)
      const pushed = fake.received[before].payload as { notification: { data: { skirl: { actions: unknown } } } }
      expect(pushed.notification.data.skirl.actions).toEqual([
        { label: 'Open gate', run: expect.stringMatching(/^[A-Za-z0-9]{10}$/) },
        { label: 'Camera', url: 'https://cam.example/' },
      ])
      expect(JSON.stringify(pushed)).not.toContain(end.url)
      expect(JSON.stringify(pushed)).not.toContain('gate-secret-9f2c')
      const tag = tagOf(fake.received[before])
      await expect.poll(() => deliveryStates(page, id), { timeout: 15_000 }).toEqual(['received'])
      await expect.poll(() => shownTitles(page, tag), { timeout: 15_000 }).toEqual(['Gate bell'])
      // Not allowed here yet: nothing is sent; the app opens on the message and asks.
      await page.evaluate(async (tag) => (await navigator.serviceWorker.ready).active?.postMessage({ type: 'skirl-click', tag, action: 'a0' }), tag)
      await expect(page).toHaveURL(/\/topics\/pager$/)
      const ask = row(page, 'Gate bell').getByRole('group', { name: `Open gate sends a POST request to ${end.url}.` })
      await expect(ask).toBeVisible()
      expect(end.received).toEqual([])
      await ask.getByLabel(`Always allow for pager and ${new URL(end.url).host} on this device`).check()
      await ask.getByRole('button', { name: 'Send request' }).click()
      await expect.poll(() => end.received.length).toBe(1)
      expect(end.received[0]).toMatchObject({ method: 'POST', path: '/ok', body: 'open', headers: { 'x-token': 'gate-secret-9f2c', origin: BASE } })

      // Allowed: the next notification's button sends at once, from the worker.
      const next = fake.received.length
      const again = await curlPublish(token, 'pager', 'Someone rang again', { Title: 'Gate bell again', Actions: actions })
      await expect.poll(() => fake.received.length).toBe(next + 1)
      const tag2 = tagOf(fake.received[next])
      await expect.poll(() => deliveryStates(page, again.id), { timeout: 15_000 }).toEqual(['received'])
      await expect.poll(() => shownTitles(page, tag2), { timeout: 15_000 }).toEqual(['Gate bell again'])
      await page.evaluate(async (tag) => (await navigator.serviceWorker.ready).active?.postMessage({ type: 'skirl-click', tag, action: 'a0' }), tag2)
      await expect.poll(() => end.received.length).toBe(2)
      await expect(row(page, 'Gate bell again').locator('.action-ask')).toHaveCount(0)
    } finally {
      await end.close()
    }
  })

  // A real click would make the worker open a window (clients.openWindow);
  // a headless browser has no notification to click, and the worker may not
  // open windows otherwise. So this checks that the notification arrives
  // and is confirmed with no app window, that its click target is
  // /m/{id}, and that /m/{id} opens the message.
  test('with no app window open, the notification still arrives; its target opens the message', async () => {
    // A same-origin document that is not the app, to reach the worker.
    const other = await ctx.newPage()
    await other.goto('/manifest.webmanifest')
    await page.close()
    fake.deliver = await workerDelivery(await ctx.newCDPSession(other), BASE)
    const before = fake.received.length
    const { id } = await curlPublish(token, 'pager', 'arrives with the app closed', { Title: 'While closed', Priority: '4' })
    await expect.poll(() => fake.received.length, { message: 'the server sent the push' }).toBe(before + 1)
    await expect.poll(() => deliveryStates(other, id), { message: 'the worker showed it and confirmed it', timeout: 15_000 }).toEqual(['received'])
    const target = async () =>
      other.evaluate(async (tag) => {
        const ns = (await (await navigator.serviceWorker.ready).getNotifications()).filter((n) => n.tag === tag)
        return ns.map((n) => (n.data as { url: string }).url)
      }, tagOf(fake.received[before]))
    await expect.poll(target, { timeout: 15_000 }).toEqual([`${BASE}/m/${id}`])
    page = await ctx.newPage()
    await page.goto(`/m/${id}`)
    await expect(page).toHaveURL(/\/topics\/pager$/)
    await expect(row(page, 'While closed')).toHaveClass(/is-expanded/)
    await other.close()
    fake.deliver = await workerDelivery(await ctx.newCDPSession(page), BASE)
  })

  // docs/specs/T4.md, item 2: a deleted or cleared message's notification
  // goes (Chromium here; the other browsers in docs/help/message-features.md).
  test('deleting a message in the app takes its notification away, and the next push names it', async () => {
    const before = fake.received.length
    await curlPublish(token, 'pager', 'nas01 at 97%', { Title: 'To be deleted', Priority: '4' })
    await expect.poll(() => fake.received.length).toBe(before + 1)
    const tag = tagOf(fake.received[before])
    await expect.poll(() => shownTitles(page, tag), { timeout: 15_000 }).toEqual(['To be deleted'])

    await page.goto('/topics/pager')
    const r = row(page, 'To be deleted')
    await r.getByRole('button', { name: /To be deleted/ }).click()
    await r.getByRole('button', { name: 'More actions' }).click()
    await page.getByRole('menuitem', { name: 'Delete' }).click()
    await expect(page.getByRole('alertdialog')).toContainText('Its notification goes too')
    await page.getByRole('alertdialog').getByRole('button', { name: 'Delete' }).click()
    await expect(row(page, 'To be deleted')).toHaveCount(0)
    // A withdrawal: Skirl's own JSON, nothing a browser shows by itself.
    await expect.poll(() => fake.received.length).toBe(before + 2)
    expect(fake.received[before + 1].payload).toEqual({ skirl: { v: 1, withdraw: [{ tag, time: expect.any(Number), why: 'deleted' }] } })
    await expect.poll(() => shownTitles(page, tag), { timeout: 15_000 }).toEqual([])

    // The next push names it, for the browsers that get no withdrawal.
    await curlPublish(token, 'pager', 'after the delete', { Title: 'Next one', Priority: '4' })
    await expect.poll(() => fake.received.length).toBe(before + 3)
    expect(fake.received[before + 2].payload).toMatchObject({ notification: { data: { skirl: { withdrawn: [{ tag, why: 'deleted' }] } } } })
  })

  test('a clear through the ntfy API takes the notification away', async () => {
    const before = fake.received.length
    await curlPublish(token, 'pager', 'started 02:00', { Title: 'Backup running', Priority: '4', 'X-Sequence-ID': 'nightly-backup' })
    await expect.poll(() => fake.received.length).toBe(before + 1)
    const tag = tagOf(fake.received[before])
    expect(tag).toMatch(/^t\d+:nightly-backup$/)
    await expect.poll(() => shownTitles(page, tag), { timeout: 15_000 }).toEqual(['Backup running'])
    const res = await fetch(`${BASE}/pager/nightly-backup/clear`, { method: 'PUT', headers: { Authorization: `Bearer ${token}` } })
    expect(res.status).toBe(200)
    await expect.poll(() => fake.received.length).toBe(before + 2)
    expect(fake.received[before + 1].payload).toEqual({ skirl: { v: 1, withdraw: [{ tag, time: expect.any(Number), why: 'cleared' }] } })
    await expect.poll(() => shownTitles(page, tag), { timeout: 15_000 }).toEqual([])
  })

  test('the only notification, with no window of the site open: one line takes its place, and opening the app closes it', async () => {
    // Nothing else of Skirl showing.
    await page.evaluate(async () => {
      for (const n of await (await navigator.serviceWorker.ready).getNotifications()) n.close()
    })
    const before = fake.received.length
    const { id } = await curlPublish(token, 'pager', 'the text that must go', { Title: 'Alone', Priority: '4' })
    await expect.poll(() => fake.received.length).toBe(before + 1)
    const tag = tagOf(fake.received[before])
    await expect.poll(() => shownTitles(page, tag), { timeout: 15_000 }).toEqual(['Alone'])
    // No window of this site while the withdrawal arrives.
    await page.goto('about:blank')
    expect((await page.request.delete(`/api/v1/messages/${id}`)).status()).toBe(204)
    await expect.poll(() => fake.received.length).toBe(before + 2)
    const worker = ctx.serviceWorkers()[0] ?? (await ctx.waitForEvent('serviceworker'))
    const shown = () =>
      worker.evaluate(async (t) => {
        const ns = (await (self as unknown as { registration: ServiceWorkerRegistration }).registration.getNotifications()).filter((n) => n.tag === t)
        return ns.map((n) => ({ title: n.title, body: n.body, placeholder: (n.data as { withdrawn?: boolean }).withdrawn === true }))
      }, tag)
    await expect.poll(shown, { timeout: 15_000 }).toEqual([{ title: 'This message was deleted.', body: '', placeholder: true }])
    // The app, opened, closes the line.
    await page.goto('/topics/pager')
    await expect.poll(() => shownTitles(page, tag), { timeout: 15_000 }).toEqual([])
  })

  test('opening the app closes the notification of a message deleted while this browser heard nothing', async () => {
    const before = fake.received.length
    const { id } = await curlPublish(token, 'pager', 'deleted while this device was off', { Title: 'Deleted elsewhere', Priority: '4' })
    await expect.poll(() => fake.received.length).toBe(before + 1)
    const tag = tagOf(fake.received[before])
    await expect.poll(() => shownTitles(page, tag), { timeout: 15_000 }).toEqual(['Deleted elsewhere'])
    // The withdrawal never reaches this browser, as on an iPhone.
    const deliver = fake.deliver
    fake.deliver = null
    try {
      expect((await page.request.delete(`/api/v1/messages/${id}`)).status()).toBe(204)
      await expect.poll(() => fake.received.length).toBe(before + 2)
    } finally {
      fake.deliver = deliver
    }
    expect(await shownTitles(page, tag)).toEqual(['Deleted elsewhere'])
    await page.reload()
    await expect.poll(() => shownTitles(page, tag), { timeout: 15_000 }).toEqual([])
  })

  // docs/specs/M6b.md, section 7.
  test('during quiet hours a push below their priority is skipped, and the message says why', async () => {
    await page.goto('/settings/quiet-hours')
    const quiet = page.getByRole('region', { name: 'Quiet hours' })
    // An hour either side of now, on this browser's clock and zone.
    const [from, to] = await page.evaluate(() => {
      const hhmm = (d: Date) => `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
      return [hhmm(new Date(Date.now() - 3600_000)), hhmm(new Date(Date.now() + 3600_000))]
    })
    const zone = await page.evaluate(() => Intl.DateTimeFormat().resolvedOptions().timeZone)
    await expect(quiet.getByLabel('Time zone')).toHaveValue(zone)
    await quiet.getByLabel('Quiet hours on').check()
    await quiet.getByLabel('From', { exact: true }).fill(from)
    await quiet.getByLabel('To', { exact: true }).fill(to)
    await quiet.getByLabel('Still notify me from priority').selectOption('5')
    await quiet.getByRole('button', { name: 'Save' }).click()
    await expect(quiet.getByText('Saved.')).toBeVisible()
    await page.mouse.move(0, 0)
    await page.screenshot({ path: 'e2e-results/screenshots/quiet-hours-1440.png' })

    const before = fake.received.length
    await curlPublish(token, 'pager', 'can wait', { Title: 'Quiet one', Priority: '3' })
    await page.goto('/topics/pager')
    const q = row(page, 'Quiet one')
    await q.getByRole('button', { name: /Quiet one/ }).click()
    await expect(q.getByRole('listitem').filter({ hasText: 'skipped: quiet hours' })).toBeVisible()
    expect(fake.received.length).toBe(before)
    // From priority 5 it still arrives.
    await curlPublish(token, 'pager', 'cannot wait', { Title: 'Loud one', Priority: '5' })
    await expect.poll(() => fake.received.length).toBe(before + 1)

    // Off again for the tests after this one.
    const off = await page.request.put('/api/v1/push/quiet-hours', { data: { enabled: false, from, to, days: [0, 1, 2, 3, 4, 5, 6], timezone: zone, min_priority: 5 } })
    expect(off.status()).toBe(200)
  })

  test('mute and the minimum priority skip the push, and the message says why', async () => {
    await page.goto('/topics/pager')
    await page.getByRole('button', { name: 'Mute' }).click()
    await page.getByRole('menuitem', { name: 'For 1 hour' }).click()
    await expect(page.getByText(/^Muted until/)).toBeVisible()
    const before = fake.received.length
    await curlPublish(token, 'pager', 'while muted', { Title: 'Muted one', Priority: '5' })
    const muted = row(page, 'Muted one')
    await muted.getByRole('button', { name: /Muted one/ }).click()
    await expect(muted.getByRole('listitem').filter({ hasText: 'skipped: muted' })).toBeVisible()

    await page.getByRole('button', { name: 'Unmute' }).click()
    await page.getByLabel('Notify me from priority').selectOption('5')
    await expect(page.getByLabel('Notify me from priority')).toHaveValue('5')
    await curlPublish(token, 'pager', 'not urgent enough', { Title: 'Low one', Priority: '3' })
    const low = row(page, 'Low one')
    await low.getByRole('button', { name: /Low one/ }).click()
    await expect(low.getByRole('listitem').filter({ hasText: 'skipped: below topic minimum' })).toBeVisible()
    expect(fake.received.length).toBe(before)
    await page.mouse.move(0, 0)
    await page.screenshot({ path: 'e2e-results/screenshots/topic-push-1440.png' })
  })

  // docs/specs/T5.md, section 3. Needs T5's worker (it answers
  // skirl-version and sends its build with the receipt) and server
  // (GET /api/v1/deliveries/{id}, the build in /api/v1/push/key). Last but
  // one, so that a failure here leaves the tests before it to run.
  test('"Check this device" goes green: every step passes in this browser', async () => {
    // The receipt, then a few seconds for an error report (HANDLER_MS).
    test.setTimeout(60_000)
    await page.goto('/settings/notifications')
    await page.getByRole('button', { name: 'Check this device' }).click()
    const group = page.getByRole('group', { name: 'Check this device' })
    const steps = group.locator('[data-check^="self-"]')
    await expect(steps).toHaveCount(6)
    const states = () => steps.evaluateAll((ls) => ls.map((l) => `${l.getAttribute('data-check')} ${l.getAttribute('data-status')}`))
    await expect
      .poll(states, { timeout: 30_000 })
      .toEqual(['self-permission pass', 'self-subscription pass', 'self-worker pass', 'self-test pass', 'self-arrived pass', 'self-handler pass'])
    await expect(group.locator('[data-check="self-worker"]')).toContainText(/Up to date \(build [0-9a-z]+\)\./)
    await expect(group.locator('[data-check="self-arrived"]')).toContainText('This device confirmed it')
    await expect(group.locator('[data-check="self-handler"]')).toContainText("Skirl's code on this device reported no error.")
    await expect(page.getByRole('button', { name: 'Check this device again' })).toBeEnabled()
    await page.mouse.move(0, 0)
    await group.scrollIntoViewIfNeeded()
    await page.screenshot({ path: 'e2e-results/screenshots/check-device-1440.png' })
    await axe(page, 'check this device')
  })

  // SEC3 A2: the same browser signing in again as the same person is the
  // same device, with its history; signed out, it gets nothing (DEV1).
  test('signing out and in again keeps the device as it was, and nothing arrives in between', async () => {
    await page.goto('/settings/devices')
    const before = await (await page.request.get('/api/v1/devices')).json()
    expect(before).toHaveLength(1)
    expect(before[0]).toMatchObject({ state: 'receiving' })
    await page.evaluate(() => fetch('/api/v1/auth/logout', { method: 'POST' }))
    const pushed = fake.received.length
    await curlPublish(token, 'pager', 'while signed out', { Title: 'Nobody home', Priority: '5' })
    await page.waitForTimeout(1500)
    expect(fake.received.length).toBe(pushed)

    await signIn(page, MEMBER)
    await expect
      .poll(async () => ((await (await page.request.get('/api/v1/devices')).json()) as { session?: string }[])[0]?.session, { timeout: 15_000 })
      .toBe('this')
    const after = (await (await page.request.get('/api/v1/devices')).json())[0]
    expect(after).toMatchObject({ state: 'receiving', last_received_at: before[0].last_received_at, worker_build: before[0].worker_build, label: before[0].label })
    expect(after.attention).toBeUndefined()
    await page.goto('/settings/devices')
    const item = page.getByRole('listitem').filter({ hasText: 'This device' })
    await expect(item).toContainText('Receiving, last confirmed')
    await expect(item).not.toContainText('Waiting')
    await expect(item.getByRole('button', { name: 'Send a test' })).toHaveCount(0)
    await item.getByText('History').click()
    await expect(item).toContainText('Signed in again on it: the same device')
  })

  test('turning off unsubscribes and removes the device', async () => {
    await page.goto('/settings/notifications')
    await page.getByRole('button', { name: 'Turn off' }).click()
    await expect(page.getByRole('button', { name: 'Turn on notifications' })).toBeVisible()
    await expect.poll(async () => (await (await page.request.get('/api/v1/devices')).json()).length).toBe(0)
  })
})
