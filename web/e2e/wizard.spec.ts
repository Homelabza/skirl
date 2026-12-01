// SPDX-License-Identifier: AGPL-3.0-only

// The setup wizard, Diagnostics and /install (docs/specs/M5.md, sections
// 6 to 8) on the suite's server: no proxy, plain HTTP on localhost. The
// proxy cases are in proxies.spec.ts. Step 5 uses the push tests' stubs
// (e2e/fakepush.ts) so the test notification goes sent → received.
import { randomBytes } from 'node:crypto'
import { type Browser, type BrowserContext, devices, type Page } from '@playwright/test'
import { FakePushService, stubSubscription, workerDelivery } from './fakepush.ts'
import { ADMIN, axe, BASE, expect, signIn, test, watch } from './helpers.ts'

const SAM = { username: 'sam', password: randomBytes(18).toString('base64url') }
// Only ever opens Skirl in Safari on an iPhone.
const IRIS = { username: 'iris', password: randomBytes(18).toString('base64url') }
const THEMES = ['dark', 'light'] as const
const fake = new FakePushService(Number(process.env.SKIRL_E2E_PUSH_PORT ?? 18491))

test.describe.configure({ mode: 'serial' })

test.beforeAll(async ({ browser }) => {
  await fake.start()
  const ctx = await browser.newContext()
  const page = await ctx.newPage()
  await signIn(page, ADMIN)
  for (const u of [SAM, IRIS]) {
    expect((await page.request.post('/api/v1/users', { data: { username: u.username, password: u.password } })).status()).toBe(201)
  }
  await ctx.close()
})

test.afterAll(async () => {
  await fake.stop()
})

async function themed(browser: Browser, theme: (typeof THEMES)[number], width: number, height: number): Promise<{ ctx: BrowserContext; page: Page; problems: string[] }> {
  const ctx = await browser.newContext({ viewport: { width, height }, colorScheme: theme, deviceScaleFactor: 1 })
  await ctx.addInitScript((t) => {
    try {
      localStorage.setItem('skirl.theme', t)
    } catch {
      /* not the app's document */
    }
  }, theme)
  const problems = await watch(ctx)
  const page = await ctx.newPage()
  await signIn(page, ADMIN)
  return { ctx, page, problems }
}

test('no proxy, plain HTTP on localhost: nothing fails, and step 5 sends a test that is received', async ({ browser }) => {
  const ctx = await browser.newContext({ permissions: ['notifications'], viewport: { width: 1440, height: 1000 } })
  const problems = await watch(ctx)
  const sub = fake.subscription('wizard')
  await ctx.addInitScript(stubSubscription, { endpoint: sub.endpoint, p256dh: sub.p256dh, auth: sub.auth })
  const page = await ctx.newPage()
  await signIn(page, ADMIN)
  fake.deliver = await workerDelivery(await ctx.newCDPSession(page), BASE)

  await page.goto('/setup')
  await expect(page.getByText('Setup · step 2 of 5')).toBeVisible()
  await expect(page.getByRole('textbox', { name: 'Public address' })).toHaveValue(BASE)
  await page.getByRole('button', { name: 'Use this address' }).click()

  // Step 3: every check passes; https as localhost.
  await expect(page.getByRole('heading', { name: 'Connection test' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Continue', exact: true })).toBeVisible({ timeout: 10_000 })
  await expect(page.locator('.check-line')).toHaveCount(7)
  await expect(page.locator('.check-line.is-failed, .check-line.is-warning')).toHaveCount(0)
  await expect(page.getByText('Plain HTTP on this computer counts as secure')).toBeVisible()
  await expect(page.getByText('browser → server')).toBeVisible()
  await expect(page.getByRole('listitem').filter({ hasText: 'Connection test' })).toContainText('Every check passed')
  await page.getByRole('button', { name: 'Continue', exact: true }).click()

  // Step 4: keys, push services and clock. In this build each push service
  // Diagnostics tries is the fake one (internal/push/unsafe_e2e.go), so
  // nothing outside is contacted: it is running, so every one answers
  // (RC1 review, item 12; the last test stops it).
  await expect(page.getByRole('heading', { name: 'Push keys', exact: true })).toBeVisible()
  await expect(page.getByText('Push keys are in place')).toBeVisible()
  const services = page.getByRole('region', { name: 'Push keys' })
  await expect(services).toContainText('Push services answer')
  await expect(services).toContainText('Every push service answers: Google, Mozilla and Apple.')
  await expect(page.getByText('The clocks agree')).toBeVisible()
  await page.getByRole('button', { name: 'Continue', exact: true }).click()

  // Step 5: turn on, the automatic test arrives; send another, sent → received.
  await expect(page.getByRole('heading', { name: 'Test notification' })).toBeVisible()
  const qr = page.getByRole('img', { name: `QR code for ${BASE}/install` })
  await expect.poll(() => qr.evaluate((i: HTMLImageElement) => i.complete && i.naturalWidth > 0)).toBe(true)
  await expect(page.getByText(`${BASE}/install`, { exact: true })).toBeVisible()
  // Permission is granted in this context, so the card says "Turn on".
  await page.getByRole('button', { name: /^(Allow|Turn on) notifications$/ }).click()
  await expect(page.getByRole('heading', { name: 'This device is receiving.', exact: true })).toBeVisible()
  await expect(page.locator('.wizard-devices')).toContainText('Receiving', { timeout: 15_000 })
  await page.getByRole('button', { name: 'Send a test' }).click()
  await expect(page.getByRole('status').filter({ hasText: 'Sent' })).toContainText('Sent → received', { timeout: 20_000 })
  for (const theme of THEMES) {
    await page.evaluate((t) => {
      localStorage.setItem('skirl.theme', t)
      document.documentElement.dataset.theme = t
    }, theme)
    await page.mouse.move(0, 0)
    await page.screenshot({ path: `e2e-results/screenshots/wizard-step5-1440-${theme}.png`, fullPage: true })
  }
  await axe(page, 'wizard step 5')

  // docs/specs/T1a.md, acceptance: from the wizard's end to a sender's first
  // message, without a topic's tabs, Admin or any file: Connect, curl, "It works."
  await page.getByRole('button', { name: 'Connect your first system' }).click()
  await expect(page).toHaveURL(/\/connect$/)
  await expect(page.getByRole('heading', { name: 'What is sending?' })).toBeVisible()
  await page.getByRole('button', { name: /^curl/ }).click()
  await expect(page.getByRole('heading', { name: 'Where should curl send?' })).toBeVisible()
  // flows.spec.ts made "backups" already: the suggestion moves on.
  await expect(page.getByLabel('Topic name')).toHaveValue('backups-2')
  await page.getByRole('button', { name: 'Continue' }).click()
  await expect(page.getByRole('heading', { name: /Set up curl to send to backups-2/ })).toBeVisible()
  await page.getByRole('button', { name: 'New token' }).click()
  const snippet = page.getByLabel('curl snippet')
  await expect(snippet).not.toContainText('••••')
  await page.getByRole('button', { name: /wait for its first message/ }).click()
  await expect(page.getByRole('heading', { name: 'Waiting for the first message' })).toBeVisible()
  await runShown(await snippet.innerText())
  await expect(page.getByRole('heading', { name: 'It works.' })).toBeVisible({ timeout: 5000 })
  await expect(page.locator('.connect-message')).toContainText('Nightly backup finished')
  await page.getByRole('link', { name: 'Open the topic' }).click()
  await expect(page).toHaveURL(/\/topics\/backups-2$/)
  await page.goto('/inbox')
  await expect(page.getByRole('region', { name: 'Setup' })).toHaveCount(0)
  await ctx.close()
  expect(problems).toEqual([])
})

// RC1, the owner's review of PR #31, after the walk-through above: the
// wizard's step 4 stored a run before this browser's device and its test
// existed, and Diagnostics' cards showed that run beside lists that did not
// match. And /setup after setup showed step 5 ticked but step 4 not.
test('after setup: Diagnostics says what its lists say, /setup shows every step done, a member never sees it', async ({ browser }) => {
  const ctx = await browser.newContext({ viewport: { width: 1440, height: 1000 } })
  const problems = await watch(ctx)
  const page = await ctx.newPage()
  await signIn(page, ADMIN)

  // Nothing pressed here: no run that tries every push service.
  await page.goto('/admin/diagnostics')
  await expect(page.getByRole('button', { name: 'Check again', exact: true })).toBeEnabled({ timeout: 15_000 })
  const card = (label: string) => page.locator('.diag-card').filter({ has: page.locator('.diag-card-label', { hasText: new RegExp(`^${label}$`) }) })
  await expect(card('Devices').locator('.diag-card-title')).not.toHaveText(/^(Checking…|Not checked)$/, { timeout: 15_000 })
  const table = page.locator('section[aria-labelledby="devices-h"]')
  await expect(table.locator('tbody tr').first()).toBeVisible()
  const deviceRows = table.locator('tbody tr').filter({ has: page.locator('td[data-label="Skirl build"] .mono') })
  // What the card says against what the list shows, read again while a
  // late receipt changes both: '' once they agree.
  const disagreement = async () => {
    const [sub, title] = [await card('Devices').locator('.diag-card-sub').innerText(), await card('Devices').locator('.diag-card-title').innerText()]
    const states = await deviceRows.locator('.device-status-label').allInnerTexts()
    const count = (prefix: string) => states.filter((s) => s.startsWith(prefix)).length
    const list = `${count('Receiving')} receiving, ${count('Waiting for its first notification')} waiting, ${count('Not receiving')} failing`
    const persons = new Set(await table.locator('tbody td[data-label="Person"]').allInnerTexts())
    const receiving = new Set(
      await deviceRows.filter({ has: page.locator('.device-status-label', { hasText: /^Receiving/ }) }).locator('td[data-label="Person"]').allInnerTexts(),
    )
    const n = [...persons].filter((p) => !receiving.has(p)).length
    const people = n ? `${n} ${n === 1 ? 'person' : 'people'} not receiving` : ''
    const problems = [
      sub.startsWith(list) ? '' : `the card says "${sub}", the list ${list}`,
      people ? (title === people ? '' : `the card says "${title}", the list ${people}`) : / not receiving$/.test(title) && !/device/.test(title) ? `"${title}", everyone receiving` : '',
      receiving.has(ADMIN.username) ? '' : 'the walk-through left this admin not receiving',
    ]
    return problems.filter(Boolean).join('; ')
  }
  await expect.poll(disagreement, { timeout: 15_000 }).toBe('')
  // The walk-through's test and message are in the last 24 hours.
  await expect(page.locator('.recent-item').first()).toBeVisible()
  await expect(card('Deliveries').locator('.diag-card-title')).not.toHaveText(/^(Nothing to send|None due)$/)

  await page.goto('/setup')
  await expect(page.locator('.wizard-step')).toHaveCount(5)
  await expect(page.locator('.wizard-step.is-done')).toHaveCount(5)
  // Each step drawn done, the open one too, and the open one the last: the
  // walk-through read a finished setup opened on step 3, drawn with its
  // number and Continue, as unfinished.
  await expect(page.locator('.wizard-step .wizard-step-mark')).toHaveCount(5)
  await expect(page.locator('.wizard-step-num')).toHaveCount(0)
  await expect(page.getByText('Setup · step 5 of 5')).toBeVisible()
  await expect(page.getByRole('button', { name: /^(Continue|Finish setup)$/ })).toHaveCount(0)
  await expect(page.getByText('Both finish setup.')).toHaveCount(0)
  await expect(page.locator('.wizard-step').nth(0)).toContainText(`Created · ${ADMIN.username}`)
  await expect(page.locator('.wizard-step').nth(1)).toContainText(BASE)
  await expect(page.locator('.wizard-step').nth(2)).toContainText('Every check passed', { timeout: 10_000 })
  await expect(page.locator('.wizard-step').nth(4)).toContainText(/Setup finished (today|on )/)
  await expect(page.getByRole('button', { name: 'Close' })).toBeVisible()
  // Run setup again (Diagnostics) opens the same list.
  await page.goto('/setup?step=2')
  await expect(page.getByText('Setup · step 2 of 5')).toBeVisible()
  await expect(page.locator('.wizard-step.is-done')).toHaveCount(5)
  await expect(page.locator('.wizard-step .wizard-step-mark')).toHaveCount(5)
  await ctx.close()
  expect(problems).toEqual([])

  const member = await browser.newContext()
  const memberProblems = await watch(member)
  const m = await member.newPage()
  await signIn(m, SAM)
  await m.goto('/setup')
  await expect(m).toHaveURL(/\/inbox$/)
  await expect(m.locator('.wizard')).toHaveCount(0)
  await expect(m.getByText(/Setup · step/)).toHaveCount(0)
  await member.close()
  expect(memberProblems).toEqual([])
})

/** Runs a shell snippet as shown, never printing it (it holds a token). */
async function runShown(text: string) {
  const { execFile } = await import('node:child_process')
  await new Promise<void>((resolve, reject) =>
    execFile('sh', ['-c', text], (err) => (err ? reject(new Error(`the snippet failed (exit ${(err as { code?: number }).code})`)) : resolve())),
  )
}

test('members cannot open the wizard, the admin area or any admin route', async ({ browser }) => {
  const ctx = await browser.newContext()
  const problems = await watch(ctx)
  const page = await ctx.newPage()
  await signIn(page, SAM)
  await page.goto('/setup')
  await expect(page).toHaveURL(/\/inbox$/)
  await page.goto('/admin/diagnostics')
  // What any address without a page shows, in the app's frame (docs/specs/P1.md, section 1, decision 3).
  await expect(page.getByRole('heading', { level: 1, name: 'Nothing here' })).toBeVisible()
  await expect(page.getByRole('navigation', { name: 'Main' }).getByRole('link', { name: 'Admin' })).toHaveCount(0)
  for (const [method, path] of [
    ['GET', '/api/v1/setup/probe'],
    ['GET', '/api/v1/setup/qr.svg'],
    ['PUT', '/api/v1/setup/proxy'],
    ['POST', '/api/v1/admin/diagnostics/run'],
    ['GET', '/api/v1/admin/devices'],
    ['GET', '/api/v1/admin/deliveries/recent'],
  ] as const) {
    const res = await page.request.fetch(path, { method, data: method === 'PUT' ? { enabled: true, trusted: [] } : undefined })
    expect(res.status(), `${method} ${path}`).toBe(403)
  }
  await ctx.close()
  expect(problems).toEqual([])
})

test('someone who only opened Skirl in Safari on an iPhone shows as Not installed, with the reason', async ({ browser }) => {
  // An iPhone's Safari, as Chromium can play it: the user agent and the
  // touch screen, not in standalone mode.
  const { defaultBrowserType: _, ...iphone } = devices['iPhone 15']
  const phone = await browser.newContext(iphone)
  const problems = await watch(phone)
  const p = await phone.newPage()
  const seen = p.waitForResponse((r) => r.url().endsWith('/api/v1/clients/seen'))
  await signIn(p, IRIS)
  await expect(p.getByRole('region', { name: 'Notifications' })).toContainText('Add Skirl to your Home Screen')
  expect((await seen).status()).toBe(204)
  expect((await seen).request().postDataJSON()).toEqual({ platform: 'Safari on iOS', installed: false, push: 'not_installed' })
  await phone.close()
  expect(problems).toEqual([])

  for (const theme of THEMES) {
    const { ctx, page, problems: probs } = await themed(browser, theme, 1440, 1000)
    await page.goto('/admin/diagnostics')
    const iris = page.getByRole('row').filter({ hasText: 'iris' })
    await expect(iris).toContainText('iPhone, Safari tab')
    await expect(iris).toContainText('Not installed')
    await expect(iris).toContainText('iPhones only get notifications from the Home Screen app, not from a Safari tab.')
    await expect(iris.getByRole('button', { name: 'Copy install link' })).toBeVisible()
    await expect(page.getByText(/checked/)).toBeVisible({ timeout: 10_000 })
    await expect(page.getByRole('button', { name: 'Check again', exact: true })).toBeEnabled({ timeout: 10_000 })
    await expect(page.getByRole('navigation', { name: 'Admin' }).getByRole('link', { name: /Diagnostics/ })).toBeVisible()
    await page.mouse.move(0, 0)
    await page.screenshot({ path: `e2e-results/screenshots/diagnostics-1440-${theme}.png`, fullPage: true })
    await axe(page, `diagnostics (${theme})`)
    await ctx.close()
    expect(probs).toEqual([])
  }
})

test('the wizard at 390 wide', async ({ browser }) => {
  for (const theme of THEMES) {
    const { ctx, page, problems } = await themed(browser, theme, 390, 844)
    await page.goto('/setup?step=3')
    await expect(page.getByRole('button', { name: 'Continue', exact: true })).toBeVisible({ timeout: 10_000 })
    await page.mouse.move(0, 0)
    await page.screenshot({ path: `e2e-results/screenshots/wizard-390-${theme}.png`, fullPage: true })
    await axe(page, `wizard at 390 (${theme})`)
    await ctx.close()
    expect(problems).toEqual([])
  }
})

test('/install signs in first, then shows the notification card full page', async ({ browser }) => {
  const ctx = await browser.newContext()
  const problems = await watch(ctx)
  const page = await ctx.newPage()
  await page.goto('/install')
  await expect(page).toHaveURL(/\/login\?next=%2Finstall$/)
  await page.getByLabel('Username', { exact: true }).fill(SAM.username)
  await page.getByLabel('Password', { exact: true }).fill(SAM.password)
  await page.getByRole('button', { name: 'Sign in' }).click()
  await expect(page).toHaveURL(/\/install$/)
  await expect(page.getByRole('heading', { name: 'Get alerts on this device.' })).toBeVisible()
  await expect(page.getByRole('navigation', { name: 'Main' })).toHaveCount(0)
  await ctx.close()
  expect(problems).toEqual([])
})

// RC1 review, item 12: the push services check fails as the test arranges
// it. With the fake push service, every push service's stand-in, stopped,
// none answers and the wizard says so; nothing outside was tried.
test('the push services check fails when none can be reached', async ({ browser }) => {
  const { ctx, page, problems } = await themed(browser, 'light', 1440, 1000)
  await fake.stop()
  try {
    await page.goto('/setup?step=4')
    const services = page.getByRole('region', { name: 'Push keys' })
    await expect(services).toContainText('Push services cannot be reached', { timeout: 15_000 })
    await expect(services).toContainText('No push service can be reached from this server.')
    await expect(services).toContainText('Google (Chrome, Android): the connection was refused or dropped')
  } finally {
    await fake.start()
  }
  await ctx.close()
  expect(problems).toEqual([])
})
