// SPDX-License-Identifier: AGPL-3.0-only

// docs/specs/T1a.md, section 3: no page needs a reload to show a change
// made somewhere else. Two signed-in browsers; a change made in one
// appears in the other within 3 s, on every page the spec lists. A Skirl
// of its own (e2e/firstload.ts).

import { type Browser, type BrowserContext, type Page, request as apiRequest } from '@playwright/test'
import { FakePushService } from './fakepush.ts'
import { startSkirl } from './firstload.ts'
import { expect, test, watch } from './helpers.ts'
import { SETUP_HEADERS } from './setupToken.ts'

const PORT = Number(process.env.SKIRL_E2E_LIVE_PORT ?? 18540)
const ORIGIN = `http://127.0.0.1:${PORT}`
const ADMIN = { username: 'live', password: 'live-not-a-real-password' }
const WITHIN = { timeout: 3000 }

let skirl: { stop: () => void }
let fake: FakePushService
/** Browser A makes the changes; browser B shows them. */
let a: { ctx: BrowserContext; page: Page; problems: string[] }
let b: { ctx: BrowserContext; page: Page; problems: string[] }

test.describe.configure({ mode: 'serial' })

async function signedIn(browser: Browser) {
  const ctx = await browser.newContext({ baseURL: ORIGIN })
  const problems = await watch(ctx)
  const page = await ctx.newPage()
  const res = await page.request.post('/api/v1/auth/login', { data: ADMIN })
  expect(res.status()).toBe(200)
  return { ctx, page, problems }
}

test.beforeAll(async ({ browser }) => {
  skirl = await startSkirl(PORT, 'live')
  const api = await apiRequest.newContext({ baseURL: ORIGIN })
  expect((await api.post('/api/v1/setup/admin', { data: { ...ADMIN, display_name: 'Live' }, headers: SETUP_HEADERS })).status()).toBe(201)
  await api.dispose()
  fake = new FakePushService(Number(process.env.SKIRL_E2E_PUSH_PORT ?? 18491))
  await fake.start()
  a = await signedIn(browser)
  b = await signedIn(browser)
  // A topic both are subscribed to, made by A.
  expect((await a.page.request.post('/api/v1/topics', { data: { name: 'live-ops' } })).status()).toBe(201)
})

test.afterAll(async () => {
  // Stopped first, so a failed check below leaves no server running.
  await a?.ctx.close()
  await b?.ctx.close()
  try {
    await fake?.stop() // fails when a VAPID token was replaced too soon
  } finally {
    skirl?.stop()
  }
  expect(a?.problems ?? [], 'browser A: console errors').toEqual([])
  expect(b?.problems ?? [], 'browser B: console errors').toEqual([])
})

/** B opens path and waits for ready; A changes something; B shows it. */
async function live(path: string, ready: (p: Page) => Promise<void>, change: (p: Page) => Promise<void>, shown: (p: Page) => Promise<void>) {
  // B's stream must be open before the change: the server replays nothing
  // (the app refetches its lists when the stream comes back, api/events.ts).
  const stream = b.page.waitForResponse((r) => r.url().endsWith('/api/v1/events'))
  await b.page.goto(path)
  await stream
  await ready(b.page)
  await change(a.page)
  await shown(b.page)
}

const post = (p: Page, url: string, data: unknown, status = 201) =>
  p.request.post(url, { data }).then((r) => expect(r.status(), `POST ${url}`).toBe(status))

test('the inbox', async () => {
  await live(
    '/inbox',
    (p) => expect(p.getByRole('navigation', { name: 'Main' })).toBeVisible(),
    (p) => post(p, '/api/v1/messages', { topic: 'live-ops', title: 'Inbox, live', message: 'x' }, 200),
    (p) => expect(p.getByRole('heading', { name: 'Inbox, live' })).toBeVisible(WITHIN),
  )
})

test('the topic list', async () => {
  await live(
    '/topics',
    (p) => expect(p.getByRole('link', { name: /live-ops/ }).first()).toBeVisible(),
    (p) => post(p, '/api/v1/topics', { name: 'live-new', visibility: 'public_read' }),
    (p) => expect(p.getByRole('main').getByRole('link', { name: /live-new/ })).toBeVisible(WITHIN),
  )
})

test("a topic's messages", async () => {
  await live(
    '/topics/live-ops',
    (p) => expect(p.getByRole('heading', { name: 'live-ops', level: 1 })).toBeVisible(),
    (p) => post(p, '/api/v1/messages', { topic: 'live-ops', title: 'In the topic, live', message: 'x' }, 200),
    (p) => expect(p.getByRole('heading', { name: 'In the topic, live' })).toBeVisible(WITHIN),
  )
})

test("a topic's Send tab: its tokens", async () => {
  await live(
    '/topics/live-ops?tab=send',
    (p) => expect(p.getByRole('tab', { name: /Send/, selected: true })).toBeVisible(),
    // The tab shows the topic's publish-only token (topicLib.ts).
    (p) => post(p, '/api/v1/tokens', { name: 'live-ops-publish', topic: 'live-ops', can_read: false, can_publish: true }),
    (p) => expect(p.locator('.send-token .mono')).toHaveText('live-ops-publish', WITHIN),
  )
})

test("a topic's Access tab", async () => {
  expect((await a.page.request.post('/api/v1/users', { data: { username: 'mia', password: 'mia-not-a-real-password' } })).status()).toBe(201)
  await live(
    '/topics/live-ops?tab=access',
    (p) => expect(p.getByRole('tab', { name: /Access/, selected: true })).toBeVisible(),
    (p) => p.request.put('/api/v1/topics/live-ops/access/mia', { data: { can_read: true, can_publish: false } }).then((r) => expect(r.status()).toBe(200)),
    (p) => expect(p.getByRole('main').getByText('mia', { exact: true })).toBeVisible(WITHIN),
  )
})

test("a topic's Settings tab", async () => {
  await live(
    '/topics/live-ops?tab=settings',
    (p) => expect(p.getByLabel('Name shown')).toHaveValue(''),
    (p) => p.request.patch('/api/v1/topics/live-ops', { data: { display_name: 'Operations' } }).then((r) => expect(r.status()).toBe(200)),
    (p) => expect(p.getByLabel('Name shown')).toHaveValue('Operations', WITHIN),
  )
})

test('Settings: devices', async () => {
  const s = fake.subscription('live-desk')
  await live(
    '/settings/devices',
    (p) => expect(p.getByRole('heading', { name: 'Devices', level: 1 })).toBeVisible(),
    (p) =>
      p.request
        .post('/api/v1/devices', {
          headers: { Origin: ORIGIN },
          data: { endpoint: s.endpoint, keys: { p256dh: s.p256dh, auth: s.auth }, label: 'Desk browser, live', platform: 'Linux', installed: false },
        })
        .then((r) => expect(r.status()).toBe(201)),
    (p) => expect(p.getByText('Desk browser, live')).toBeVisible(WITHIN),
  )
})

test('Admin → Overview', async () => {
  await live(
    '/admin/overview',
    (p) => expect(p.getByText('2 people', { exact: true })).toBeVisible(),
    (p) => post(p, '/api/v1/users', { username: 'noa', password: 'noa-not-a-real-password' }),
    (p) => expect(p.getByText('3 people', { exact: true })).toBeVisible(WITHIN),
  )
})

test('Admin → People', async () => {
  await live(
    '/admin/people',
    (p) => expect(p.getByRole('cell', { name: /noa/ }).first()).toBeVisible(),
    (p) => post(p, '/api/v1/users', { username: 'pat', password: 'pat-not-a-real-password' }),
    (p) => expect(p.getByRole('cell', { name: /pat/ }).first()).toBeVisible(WITHIN),
  )
})

test('Admin → Topics', async () => {
  await live(
    '/admin/topics',
    (p) => expect(p.getByRole('main').getByRole('link', { name: 'live-ops', exact: true })).toBeVisible(),
    (p) => post(p, '/api/v1/topics', { name: 'live-admin' }),
    (p) => expect(p.getByRole('main').getByRole('link', { name: 'live-admin', exact: true })).toBeVisible(WITHIN),
  )
})

test('Admin → Tokens', async () => {
  await live(
    '/admin/tokens',
    (p) => expect(p.getByText('live-ops-publish')).toBeVisible(),
    (p) => post(p, '/api/v1/tokens', { name: 'backup-live', topic: '', can_read: false, can_publish: true }),
    (p) => expect(p.getByText('backup-live')).toBeVisible(WITHIN),
  )
})

test('Admin → Delivery log', async () => {
  await live(
    '/admin/log',
    (p) => expect(p.getByRole('heading', { name: 'Delivery log', level: 1 })).toBeVisible(),
    (p) => post(p, '/api/v1/messages', { topic: 'live-ops', title: 'Logged, live', message: 'x' }, 200),
    (p) => expect(p.locator('table.data-table tbody tr').filter({ hasText: 'Logged, live' }).first()).toBeVisible(WITHIN),
  )
})

test('Admin → Diagnostics', async () => {
  await live(
    '/admin/diagnostics',
    (p) => expect(p.getByRole('textbox', { name: 'Public address' })).toBeVisible(),
    (p) => p.request.put('/api/v1/setup/address', { data: { base_url: 'https://notify.example.com' } }).then((r) => expect(r.status()).toBe(200)),
    (p) => expect(p.getByRole('textbox', { name: 'Public address' })).toHaveValue('https://notify.example.com', WITHIN),
  )
})

test('Admin → Templates', async () => {
  await live(
    '/admin/templates',
    (p) => expect(p.getByRole('heading', { name: 'Templates', level: 1 })).toBeVisible(),
    (p) =>
      p.request.put('/api/v1/admin/templates/live-tpl', { data: { title: '{{.title}}', message: '{{.text}}' } }).then((r) => expect(r.status()).toBe(201)),
    (p) => expect(p.getByText('live-tpl').first()).toBeVisible(WITHIN),
  )
})

// T1a-ui: the list of sections says what each is set to; each section's page.
test('Admin → Settings', async () => {
  await live(
    '/admin/settings',
    (p) => expect(p.getByRole('link', { name: /^New topics and people/ })).toContainText('Keep 30 days'),
    (p) => p.request.patch('/api/v1/admin/settings', { data: { defaults: { retention_days: 14, visibility: 'private', can_create_topics: false } } }).then((r) => expect(r.status()).toBe(200)),
    (p) => expect(p.getByRole('link', { name: /^New topics and people/ })).toContainText('Keep 14 days', WITHIN),
  )
})

test('Admin → Settings → New topics and people', async () => {
  await live(
    '/admin/settings/topics-and-people',
    (p) => expect(p.getByLabel('Keep messages (days)')).toHaveValue('14'),
    (p) => p.request.patch('/api/v1/admin/settings', { data: { defaults: { retention_days: 21, visibility: 'private', can_create_topics: false } } }).then((r) => expect(r.status()).toBe(200)),
    (p) => expect(p.getByLabel('Keep messages (days)')).toHaveValue('21', WITHIN),
  )
})
