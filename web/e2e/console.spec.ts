// SPDX-License-Identifier: AGPL-3.0-only

// The M6a flows (docs/specs/M6a.md, section 6), in the browser, after the
// wizard: an admin adds a person, makes a private topic and grants read
// access, and the person sees it; a creator runs their own topic and
// cannot touch another; a token is created, rotated and revoked from
// Settings; a topic is deleted; the delivery log filters. Then screenshots
// of every admin section and the four topic tabs (1440, both themes),
// People and Access at 390, each checked by axe.
import { randomBytes } from 'node:crypto'
import type { Browser, Page } from '@playwright/test'
import { FakePushService } from './fakepush.ts'
import { ADMIN, axe, BASE, curlPublish, expect, signIn, test, watch } from './helpers.ts'

test.describe.configure({ mode: 'serial' })

const pw = () => randomBytes(18).toString('base64url')
const DANA = { username: 'dana', password: pw() }
const ELI = { username: 'eli', password: pw() }
const PRIVATE = 'm6a-private'
const SHOTS = 'e2e-results/screenshots'

/** A second person's own browser context, watched like the test's. */
async function as(browser: Browser, user: { username: string; password: string }, viewport = { width: 1440, height: 960 }) {
  const ctx = await browser.newContext({ viewport })
  const problems = await watch(ctx)
  const page = await ctx.newPage()
  await signIn(page, user)
  return { ctx, page, problems }
}

test('an admin adds a person, makes a private topic and grants read; the person sees it', async ({ page, browser }) => {
  await signIn(page)
  await page.goto('/admin')
  await expect(page).toHaveURL(/\/admin\/overview$/)
  await page.getByRole('navigation', { name: 'Admin' }).getByRole('link', { name: 'People' }).click()
  await page.getByRole('button', { name: 'Add person' }).click()
  const form = page.getByRole('region', { name: 'Add person' })
  await form.getByLabel('User name').fill(DANA.username)
  await form.getByLabel('Display name').fill('Dana')
  await form.getByLabel('Initial password').fill(DANA.password)
  await form.getByLabel(/May create topics/).uncheck()
  await form.getByRole('button', { name: 'Add person' }).click()
  await expect(page.getByText(`Added ${DANA.username}.`)).toBeVisible()
  await expect(page.getByRole('cell', { name: /Dana/ })).toBeVisible()

  await page.getByRole('navigation', { name: 'Admin' }).getByRole('link', { name: 'Topics' }).click()
  await page.getByRole('button', { name: 'New topic' }).click()
  await page.getByLabel('Name', { exact: true }).fill(PRIVATE)
  await page.getByLabel('Without signing in').selectOption('private')
  await page.getByRole('button', { name: 'Create topic' }).click()
  await expect(page).toHaveURL(new RegExp(`/topics/${PRIVATE}\\?tab=access$`))
  await expect(page.getByRole('tab', { name: 'Access' })).toHaveAttribute('aria-selected', 'true')

  await page.getByLabel('Add a person').fill(DANA.username)
  await page.getByRole('button', { name: 'Add', exact: true }).click()
  await expect(page.getByText(`Added ${DANA.username}.`)).toBeVisible()
  await expect(page.getByRole('checkbox', { name: 'Dana can read' })).toBeChecked()
  await expect(page.getByRole('checkbox', { name: 'Dana can send' })).not.toBeChecked()

  const dana = await as(browser, DANA)
  await dana.page.goto('/topics')
  await dana.page.getByRole('link', { name: PRIVATE, exact: true }).first().click()
  await expect(dana.page.getByRole('heading', { name: PRIVATE, level: 1 })).toBeVisible()
  // Read only: messages, no tabs to send or run it.
  await expect(dana.page.getByRole('tablist')).toHaveCount(0)
  await expect(dana.page.getByRole('heading', { name: 'Messages' })).toBeVisible()
  await dana.ctx.close()
  expect(dana.problems).toEqual([])
})

test('a creator runs their own topic and cannot touch another', async ({ page, browser }) => {
  await signIn(page)
  expect((await page.request.post('/api/v1/users', { data: { username: ELI.username, password: ELI.password, can_create_topics: true } })).status()).toBe(201)
  expect((await page.request.put(`/api/v1/topics/${PRIVATE}/access/${ELI.username}`, { data: { can_read: true, can_publish: true } })).status()).toBe(200)

  const eli = await as(browser, ELI)
  const p = eli.page
  // A topic made by its first message is hers to run.
  await p.goto('/topics')
  await p.getByLabel('Topic', { exact: true }).fill('eli-home')
  await p.getByLabel('Text', { exact: true }).fill('hello')
  await p.getByRole('button', { name: 'Send' }).click()
  await expect(p).toHaveURL(/\/topics\/eli-home$/)
  for (const tab of ['Messages', 'Send to this topic', 'Access', 'Settings']) await expect(p.getByRole('tab', { name: tab })).toBeVisible()
  await p.getByRole('tab', { name: 'Access' }).click()
  await p.getByLabel('Add a person').fill(DANA.username)
  await p.getByRole('button', { name: 'Add', exact: true }).click()
  await expect(p.getByRole('checkbox', { name: 'Dana can read' })).toBeChecked()
  // Controlled by the server's answer: click, then wait for it.
  await p.getByRole('radio', { name: 'Anyone can read', exact: true }).click()
  await expect(p.getByRole('radio', { name: 'Anyone can read', exact: true })).toBeChecked()
  await expect(p.getByRole('radio', { name: 'Anyone can read', exact: true })).toHaveAccessibleDescription(/Anyone can read without signing in/)
  await p.getByRole('tab', { name: 'Settings' }).click()
  await p.getByLabel('Keep messages').fill('7')
  await p.getByRole('button', { name: 'Save' }).click()
  await expect(p.getByText('Saved.')).toBeVisible()
  await expect(p.getByText('Keeps messages 7 days')).toBeVisible()

  // The admin's topic: she may read and send, not run it.
  await p.goto(`/topics/${PRIVATE}?tab=access`)
  await expect(p.getByRole('tab', { name: 'Send to this topic' })).toBeVisible()
  await expect(p.getByRole('tab', { name: 'Access' })).toHaveCount(0)
  await expect(p.getByRole('tab', { name: 'Messages' })).toHaveAttribute('aria-selected', 'true')
  expect((await p.request.put(`/api/v1/topics/${PRIVATE}/access/${DANA.username}`, { data: { can_read: true, can_publish: true } })).status()).toBe(403)
  expect((await p.request.get(`/api/v1/topics/${PRIVATE}/access`)).status()).toBe(403)
  expect((await p.request.delete(`/api/v1/topics/${PRIVATE}`)).status()).toBe(403)
  await eli.ctx.close()
  expect(eli.problems).toEqual([])
})

test('a token is created, rotated and revoked from Settings', async ({ browser }) => {
  const eli = await as(browser, ELI)
  const p = eli.page
  await p.goto('/settings/tokens')
  const section = p.getByRole('region', { name: 'Access tokens' })
  await section.getByLabel('Name', { exact: true }).fill('e2e script')
  await section.getByLabel('Limit to one topic').fill('eli-home')
  await section.getByRole('button', { name: 'Create token' }).click()
  const shown = p.getByRole('region', { name: 'New secret for e2e script' })
  await expect(shown).toContainText('It will not be shown again.')
  const first = (await shown.locator('.secret-value').textContent()) ?? ''
  expect(first).toMatch(/^tk_[a-z0-9]{29}$/)
  await curlPublish(first, 'eli-home', 'from the first secret')
  await shown.getByRole('button', { name: 'I have copied it' }).click()
  await expect(shown).toHaveCount(0)
  await expect(section.getByText(`tk_••••••••${first.slice(-4)}`)).toBeVisible()

  await section.getByRole('button', { name: 'Rotate e2e script' }).click()
  await expect(shown).toBeVisible()
  const second = (await shown.locator('.secret-value').textContent()) ?? ''
  expect(second).toMatch(/^tk_[a-z0-9]{29}$/)
  expect(second).not.toBe(first)
  await expect(curlPublish(first, 'eli-home', 'old secret')).rejects.toThrow(/40101/)
  await curlPublish(second, 'eli-home', 'from the rotated secret')
  await shown.getByRole('button', { name: 'I have copied it' }).click()

  await section.getByRole('button', { name: 'Revoke e2e script' }).click()
  await section.getByRole('button', { name: 'Revoke now' }).click()
  await expect(section.getByText('e2e script')).toHaveCount(0)
  await expect(curlPublish(second, 'eli-home', 'revoked')).rejects.toThrow(/40101/)
  await eli.ctx.close()
  expect(eli.problems).toEqual([])
})

// SEC3 AUTH7: a token that reads is made only with the current password,
// and a password change asks which of the tokens made before it to revoke.
test('a reading token needs the password; a password change asks about older tokens', async ({ browser }) => {
  const eli = await as(browser, ELI)
  const p = eli.page
  await p.goto('/settings/tokens')
  const section = p.getByRole('region', { name: 'Access tokens' })
  await section.getByLabel('Name', { exact: true }).fill('reader script')
  await section.getByRole('checkbox', { name: 'Read messages' }).check()
  await expect(section.getByRole('button', { name: 'Create token' })).toBeDisabled()
  await section.getByLabel('Your current password').fill('not-it-at-all')
  await section.getByRole('button', { name: 'Create token' }).click()
  await expect(section.getByText('Wrong username or password.')).toBeVisible()
  await section.getByLabel('Your current password').fill(ELI.password)
  await section.getByRole('button', { name: 'Create token' }).click()
  const shown = p.getByRole('region', { name: 'New secret for reader script' })
  const secret = (await shown.locator('.secret-value').textContent()) ?? ''
  expect(secret).toMatch(/^tk_[a-z0-9]{29}$/)
  await shown.getByRole('button', { name: 'I have copied it' }).click()
  await expect(section.getByText(/made in the app/).first()).toBeVisible()

  const next = pw()
  await p.goto('/settings/password')
  await p.getByLabel('Current password').fill(ELI.password)
  await p.getByLabel('New password', { exact: true }).fill(next)
  await p.getByLabel('New password again').fill(next)
  await p.getByRole('button', { name: 'Change password' }).click()
  ELI.password = next
  const ask = p.getByRole('region', { name: 'Revoke tokens made before?' })
  await expect(ask.getByRole('checkbox', { name: 'Revoke reader script' })).toBeChecked()
  await expect(ask).toContainText('made in the app')
  await ask.getByRole('button', { name: 'Revoke this token' }).click()
  await expect(ask).toHaveCount(0)
  const res = await p.request.get('/v1/account', { headers: { Authorization: `Bearer ${secret}` } })
  expect(res.status(), 'the revoked token').toBe(401)
  await eli.ctx.close()
  expect(eli.problems).toEqual([])
})

test('a topic is deleted from its Settings tab', async ({ page, browser }) => {
  const eli = await as(browser, ELI)
  const p = eli.page
  await p.goto('/topics/eli-home?tab=settings')
  await expect(p.getByText(/Its 3 messages go with it/)).toBeVisible()
  const del = p.getByRole('button', { name: 'Delete topic' })
  await expect(del).toBeDisabled()
  // The name to type is shown as it must be typed, not in the label's capitals (RC1).
  await expect(p.locator('label', { hasText: /to confirm/i })).toHaveText('TYPE eli-home TO CONFIRM', { useInnerText: true })
  await p.getByLabel('Type eli-home to confirm').fill('eli-home')
  await del.click()
  await expect(p).toHaveURL(/\/topics$/)
  await expect(p.getByRole('link', { name: 'eli-home', exact: true })).toHaveCount(0)
  // To a member a topic that is gone looks like one they cannot use; to an admin, it is gone.
  expect((await p.request.get('/api/v1/topics/eli-home')).status()).toBe(403)
  await signIn(page)
  expect((await page.request.get('/api/v1/topics/eli-home')).status()).toBe(404)
  await eli.ctx.close()
  expect(eli.problems).toEqual([])
})

test('the delivery log filters', async ({ page, browser }) => {
  const fake = new FakePushService(Number(process.env.SKIRL_E2E_PUSH_PORT ?? 18491))
  await fake.start()
  try {
    // Two of Dana's devices: one the push service knows, one it answers 404.
    const dana = await as(browser, DANA)
    const desk = fake.subscription('dana-desk')
    const gone = { ...fake.subscription('dana-phone'), endpoint: `http://127.0.0.1:${fake.port}/push/unknown` }
    for (const [s, label] of [
      [desk, 'Desk browser'],
      [gone, 'Old phone'],
    ] as const) {
      const res = await dana.page.request.post('/api/v1/devices', {
        headers: { Origin: BASE },
        data: { endpoint: s.endpoint, keys: { p256dh: s.p256dh, auth: s.auth }, label, platform: 'Linux', installed: false },
      })
      expect(res.status(), `register ${label}`).toBe(201)
    }
    await dana.ctx.close()

    await signIn(page)
    const sent = await page.request.post('/api/v1/messages', { data: { topic: PRIVATE, title: 'Disk full', message: 'Volume 2 is at 98%.' } })
    expect(sent.status()).toBe(200)
    await expect.poll(() => fake.received.length).toBeGreaterThanOrEqual(1)

    await page.goto('/admin/log')
    const rows = page.locator('table.data-table tbody tr')
    // The admin's own browser (from the wizard) is subscribed too: Dana's two, and more.
    await expect.poll(() => rows.filter({ hasText: 'Disk full' }).count()).toBeGreaterThanOrEqual(2)
    await page.getByLabel('Person').fill(DANA.username)
    await page.getByRole('button', { name: 'Filter' }).click()
    await expect(page).toHaveURL(/user=dana/)
    await expect(rows.filter({ hasText: 'Disk full' })).toHaveCount(2)
    await page.getByLabel('Status').selectOption('failed')
    await expect(page).toHaveURL(/status=failed/)
    await expect(rows).toHaveCount(1)
    await expect(rows.first()).toContainText('Old phone')
    await expect(rows.first()).toContainText('push service refused: 404')
    await page.getByRole('button', { name: 'Clear' }).click()
    await expect(page).toHaveURL(/\/admin\/log$/)
    await page.getByLabel('Person').fill(DANA.username)
    await page.getByLabel('Topic').fill('no-such-topic')
    await page.getByRole('button', { name: 'Filter' }).click()
    await expect(page.getByText('Nothing matches these filters.')).toBeVisible()
    await page.getByLabel('Topic').fill(PRIVATE)
    await page.getByRole('button', { name: 'Filter' }).click()
    await expect(rows).toHaveCount(2)
    await page.getByRole('button', { name: 'Desk browser' }).first().click()
    await expect(page).toHaveURL(/device=\d+/)
    await expect(rows).toHaveCount(1)
    await expect(page.getByRole('button', { name: 'Desk browser only ✕' })).toHaveAttribute('aria-pressed', 'true')
    // A test notification belongs to no topic, and its Topic says so (the
    // RC1 last pass, item 11): here and on a phone's card, the same cell.
    const filteredLog = page.url()
    const deskId = new URL(filteredLog).searchParams.get('device')
    const tested = await page.request.post(`/api/v1/admin/devices/${deskId}/test`, { headers: { Origin: BASE } })
    expect(tested.status(), 'a test to Desk browser').toBeLessThan(300)
    await page.goto(filteredLog.replace(/[?&]topic=[^&]*/, ''))
    const testRow = rows.filter({ has: page.locator('td[data-label="Message"]', { hasText: 'Test notification' }) }).first()
    await expect(testRow.locator('td[data-label="Topic"]')).toHaveText('Test notification')
    await page.goto(filteredLog)
    await expect(rows).toHaveCount(1)
    // A row opens its message.
    await rows.first().getByRole('link', { name: 'Disk full' }).click()
    await expect(page).toHaveURL(new RegExp(`/topics/${PRIVATE}`))
    await expect(page.getByRole('heading', { name: 'Disk full' })).toBeVisible()

    // Diagnostics' Deliveries card links to the failed ones: the delivery
    // log, Status set to Failed, and the device when only one is failing
    // (the link once went to /admin/deliveries, an API path, and the app
    // said "Nothing here"). Old phone fails here, and so may a device of an
    // earlier test.
    await page.goto('/admin/diagnostics')
    const again = page.getByRole('button', { name: 'Check again', exact: true })
    await expect(again).toBeEnabled({ timeout: 15_000 })
    await again.click()
    const deliveries = page.locator('.diag-card').filter({ hasText: 'Deliveries' })
    await expect(deliveries).toContainText('failed', { timeout: 15_000 })
    await deliveries.getByRole('button', { name: 'What to do' }).click()
    await page.getByRole('region', { name: 'Deliveries: what to do' }).getByRole('link', { name: 'Open the failed deliveries' }).click()
    await expect(page).toHaveURL(/\/admin\/log\?status=failed(&device=\d+)?$/)
    await expect(page.getByRole('heading', { name: 'Delivery log' })).toBeVisible()
    await expect(page.getByLabel('Status')).toHaveValue('failed')
    const device = new URL(page.url()).searchParams.get('device')
    // The device by its name, not its id (the RC1 last pass, item 10).
    if (device) await expect(page.getByRole('button', { name: 'Old phone only ✕' })).toHaveAttribute('aria-pressed', 'true')
    await expect(rows.filter({ hasText: 'Old phone' })).toHaveCount(1)
    await expect(rows.filter({ hasNotText: 'Failed' })).toHaveCount(0)
  } finally {
    await fake.stop()
  }
})

const THEMES = ['light', 'dark'] as const

async function themed(browser: Browser, theme: (typeof THEMES)[number], width: number, height: number) {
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
  await page.mouse.move(0, 0)
  return { ctx, page, problems }
}

async function shot(page: Page, name: string, ready: () => Promise<void>) {
  await ready()
  await page.mouse.move(0, 0)
  await page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true })
  await page.evaluate(() => (document.activeElement as HTMLElement | null)?.blur())
}

for (const theme of THEMES) {
  test(`admin sections and topic tabs at 1440, ${theme}`, async ({ browser }) => {
    const { ctx, page, problems } = await themed(browser, theme, 1440, 960)
    const sections: [string, string, () => Promise<void>][] = [
      ['overview', '/admin/overview', () => expect(page.getByRole('heading', { name: 'Busiest topics' })).toBeVisible()],
      ['people', '/admin/people', () => expect(page.getByRole('cell', { name: /Dana/ })).toBeVisible()],
      ['topics', '/admin/topics', () => expect(page.getByRole('link', { name: PRIVATE, exact: true })).toBeVisible()],
      ['tokens', '/admin/tokens', () => expect(page.getByRole('heading', { name: 'Tokens', level: 1 })).toBeVisible()],
      ['log', '/admin/log', () => expect(page.getByRole('link', { name: 'Disk full' }).first()).toBeVisible()],
      ['diagnostics', '/admin/diagnostics', () => expect(page.getByRole('heading', { name: 'Devices' })).toBeVisible()],
      ['settings', '/admin/settings', () => expect(page.getByRole('link', { name: /^Rate limits/ })).toBeVisible()],
    ]
    for (const [name, path, ready] of sections) {
      await page.goto(path)
      await shot(page, `admin-${name}-1440-${theme}`, ready)
      await axe(page, `admin ${name} (${theme})`)
    }
    await page.goto('/admin/people')
    await page.getByRole('button', { name: `Edit ${DANA.username}` }).click()
    await shot(page, `admin-people-edit-1440-${theme}`, () => expect(page.getByRole('region', { name: `Edit ${DANA.username}` })).toBeVisible())
    await axe(page, `admin person (${theme})`)

    const tabs: [string, string, () => Promise<void>][] = [
      ['messages', '', () => expect(page.getByRole('heading', { name: 'Disk full' })).toBeVisible()],
      ['send', '?tab=send', () => expect(page.getByRole('heading', { name: "Pick what's sending" })).toBeVisible()],
      ['access', '?tab=access', () => expect(page.getByRole('checkbox', { name: 'Dana can read' })).toBeVisible()],
      ['settings', '?tab=settings', () => expect(page.getByRole('heading', { name: 'Delete topic' })).toBeVisible()],
    ]
    for (const [name, q, ready] of tabs) {
      await page.goto(`/topics/${PRIVATE}${q}`)
      await shot(page, `topic-${name}-1440-${theme}`, ready)
      await axe(page, `topic ${name} (${theme})`)
    }
    // Every sender's snippet, for axe; Home Assistant's is steps, Uptime Kuma's a form.
    await page.goto(`/topics/${PRIVATE}?tab=send`)
    for (const s of ['Uptime Kuma', 'Home Assistant']) {
      await page.getByRole('button', { name: s, exact: true }).click()
      await axe(page, `topic send ${s} (${theme})`)
    }
    await ctx.close()
    expect(problems).toEqual([])
  })

  test(`People and Access at 390, ${theme}`, async ({ browser }) => {
    const { ctx, page, problems } = await themed(browser, theme, 390, 844)
    await page.goto('/admin/people')
    await shot(page, `admin-people-390-${theme}`, () => expect(page.getByText('Dana', { exact: true })).toBeVisible())
    await axe(page, `phone people (${theme})`)
    await page.goto(`/topics/${PRIVATE}?tab=access`)
    await shot(page, `topic-access-390-${theme}`, () => expect(page.getByRole('checkbox', { name: 'Dana can read' })).toBeVisible())
    await axe(page, `phone access (${theme})`)
    // Nothing wider than the screen.
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
    expect(overflow).toBeLessThanOrEqual(0)
    await ctx.close()
    expect(problems).toEqual([])
  })
}
