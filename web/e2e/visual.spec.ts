// SPDX-License-Identifier: AGPL-3.0-only

// Screenshots for review (inbox and topic at 1440×960, the inbox at
// 390×844, both themes) and the accessibility pass (sign-in, inbox, topic
// and search, both themes: no serious or critical axe findings).
//
// A member with topics of their own, so the screens show a realistic inbox
// rather than what the flows left behind.
import { randomBytes } from 'node:crypto'
import type { Browser } from '@playwright/test'
import { ADMIN, axe, createToken, curlPublish, expect, row, signIn, test, watch } from './helpers.ts'

const MEMBER = { username: 'river', password: randomBytes(18).toString('base64url') }
const SHOTS = 'e2e-results/screenshots'
const THEMES = ['dark', 'light'] as const

test.describe.configure({ mode: 'serial' })

test.beforeAll(async ({ browser }) => {
  const ctx = await browser.newContext()
  const page = await ctx.newPage()
  await signIn(page, ADMIN)
  const res = await page.request.post('/api/v1/users', { data: { username: MEMBER.username, password: MEMBER.password, display_name: 'River' } })
  expect(res.status()).toBe(201)
  await ctx.close()

  const mctx = await browser.newContext()
  const mp = await mctx.newPage()
  await signIn(mp, MEMBER)
  const tok = await createToken(mp.request, 'screenshots')
  // Oldest first; the inbox shows them newest first.
  await curlPublish(tok, 'nightly', 'pve-01 → offsite. 14 VMs, no errors.', { Title: 'Nightly backup finished', Tags: 'pve' })
  await curlPublish(tok, 'ci', 'main · 4m 12s', { Title: 'Build #218 passed' })
  await curlPublish(tok, 'updates', '4 container images have updates', { Priority: '2' })
  await curlPublish(tok, 'nightly', '1 VM skipped: snapshot lock held.', { Title: 'Nightly backup finished with warnings', Priority: '4' })
  await curlPublish(tok, 'cameras', 'Detected for 9 seconds at the front door camera.', { Title: 'Person at front door' })
  await curlPublish(tok, 'nightly', 'pve-01 → offsite. 14 VMs, no errors. Log: https://nas.example.com/backups/218', { Title: 'Nightly backup finished' })
  await curlPublish(tok, 'storage', 'SMART attribute 5 went from 8 to 24 since yesterday.', { Title: 'Disk 3: reallocated sectors rising', Priority: '4', Tags: 'warning,disk' })
  await curlPublish(tok, 'alerts-uptime', '3 failed checks from 2 probes. Last success at 21:46.', {
    Title: 'Mail server: SMTP port 25 not responding',
    Priority: '5',
    Actions: 'http, Acknowledge, https://status.example.com/ack; view, Open monitor, https://status.example.com/mail',
  })
  // Some already read, as in the mockup.
  for (const title of ['Build #218 passed', '4 container images have updates', 'Nightly backup finished with warnings']) {
    const list = await mp.request.get(`/api/v1/messages?q=${encodeURIComponent(title)}`)
    const { messages } = (await list.json()) as { messages: { id: string; title?: string; message: string }[] }
    const m = messages.find((x) => (x.title || x.message) === title)
    expect(m, title).toBeTruthy()
    expect((await mp.request.post(`/api/v1/messages/${m?.id}/read`)).status()).toBe(204)
  }
  await mctx.close()
})

async function themed(browser: Browser, theme: (typeof THEMES)[number], width: number, height: number, signedIn = true) {
  const ctx = await browser.newContext({ viewport: { width, height }, colorScheme: theme, deviceScaleFactor: 1 })
  // Runs in every document, about:blank included, where storage is refused.
  await ctx.addInitScript((t) => {
    try {
      localStorage.setItem('skirl.theme', t)
    } catch {
      /* not the app's document */
    }
  }, theme)
  const problems = await watch(ctx)
  const page = await ctx.newPage()
  if (signedIn) await signIn(page, MEMBER)
  // Nothing hovered in the screenshots.
  await page.mouse.move(0, 0)
  return { ctx, page, problems }
}

for (const theme of THEMES) {
  test(`inbox and topic at 1440×960, ${theme}`, async ({ browser }) => {
    const { ctx, page, problems } = await themed(browser, theme, 1440, 960)
    await expect(row(page, 'Mail server: SMTP port 25 not responding')).toBeVisible()
    // Eight messages, seven rows: the two "Nightly backup finished" from one
    // sender are repeats, one row marked ×2 (docs/specs/RC7.md).
    await expect(page.locator('article.row')).toHaveCount(7)
    await expect(row(page, 'Nightly backup finished').getByRole('button', { name: /^2 times: Nightly backup finished/ })).toBeVisible()
    await page.screenshot({ path: `${SHOTS}/inbox-1440-${theme}.png` })
    // Open the urgent one for the accessibility pass: actions and the row menu.
    await row(page, 'Mail server').getByRole('button', { name: /Mail server/ }).click()
    await expect(row(page, 'Mail server').getByRole('link', { name: 'Open monitor' })).toBeVisible()
    await axe(page, `inbox (${theme})`)
    // Back to unread, so every screenshot shows it as the mockup does.
    await row(page, 'Mail server').getByRole('button', { name: 'More actions' }).click()
    await page.getByRole('menuitem', { name: 'Mark unread' }).click()
    await expect(row(page, 'Mail server')).toHaveClass(/is-unread/)

    await page.goto('/topics/nightly')
    await expect(row(page, 'Nightly backup finished with warnings')).toBeVisible()
    await page.screenshot({ path: `${SHOTS}/topic-1440-${theme}.png` })
    await axe(page, `topic (${theme})`)

    await page.goto('/search?q=disk')
    await expect(row(page, 'Disk 3')).toBeVisible()
    await axe(page, `search (${theme})`)
    await ctx.close()
    expect(problems).toEqual([])
  })

  test(`inbox at 390×844, ${theme}`, async ({ browser }) => {
    const { ctx, page, problems } = await themed(browser, theme, 390, 844)
    await expect(row(page, 'Mail server: SMTP port 25 not responding')).toBeVisible()
    await expect(page.getByRole('navigation', { name: 'Sections' })).toBeVisible()
    await expect(page.getByRole('navigation', { name: 'Main' })).toBeHidden()
    // Touch targets: at least 44 px high.
    for (const el of await page.locator('.tabbar a, .filters button, .row-hit').all()) {
      const box = await el.boundingBox()
      expect(box?.height ?? 0).toBeGreaterThanOrEqual(44)
    }
    await page.screenshot({ path: `${SHOTS}/inbox-390-${theme}.png` })
    await axe(page, `phone inbox (${theme})`)
    await ctx.close()
    expect(problems).toEqual([])
  })

  test(`sign-in, ${theme}`, async ({ browser }) => {
    const { ctx, page, problems } = await themed(browser, theme, 1440, 960, false)
    await page.goto('/login')
    await expect(page.getByRole('heading', { name: 'Account', exact: true })).toBeVisible()
    // A wrong password: the error is shown, and checked by axe too.
    await page.getByLabel('Username', { exact: true }).fill(MEMBER.username)
    await page.getByLabel('Password', { exact: true }).fill('not-the-password')
    await page.getByRole('button', { name: 'Sign in' }).click()
    await expect(page.getByRole('alert')).toHaveText('Wrong username or password.')
    await axe(page, `sign-in (${theme})`)
    await ctx.close()
    expect(problems).toEqual([])
  })
}
