// SPDX-License-Identifier: AGPL-3.0-only

// docs/specs/T3.md, items 3 and 4, in a browser against a Skirl of its own:
// Overview and Diagnostics say the same about the server checks, and every
// check has a card; a proxy save that signs people out asks first, saying
// how many are signed in.

import { type BrowserContext, type Page, request as apiRequest } from '@playwright/test'
import { startSkirl } from './firstload.ts'
import { expect, test, watch } from './helpers.ts'
import { SETUP_HEADERS } from './setupToken.ts'

const PORT = Number(process.env.SKIRL_E2E_AGREE_PORT ?? 18845)
const ORIGIN = `http://127.0.0.1:${PORT}`
const ADMIN = { username: 'agree', password: 'agree-not-a-real-password' }
const MEMBER = { username: 'kim', password: 'kim-not-a-real-password' }

let skirl: { stop: () => void }
let admin: { ctx: BrowserContext; page: Page; problems: string[] }

test.describe.configure({ mode: 'serial' })

test.beforeAll(async ({ browser }) => {
  skirl = await startSkirl(PORT, 'agree')
  const api = await apiRequest.newContext({ baseURL: ORIGIN })
  expect((await api.post('/api/v1/setup/admin', { data: { ...ADMIN, display_name: 'Agree' }, headers: SETUP_HEADERS })).status()).toBe(201)
  await api.dispose()
  const ctx = await browser.newContext({ baseURL: ORIGIN })
  const problems = await watch(ctx)
  const page = await ctx.newPage()
  expect((await page.request.post('/api/v1/auth/login', { data: ADMIN })).status()).toBe(200)
  expect((await page.request.put('/api/v1/setup/address', { data: { base_url: ORIGIN } })).status()).toBe(200)
  admin = { ctx, page, problems }
})

test.afterAll(async () => {
  // Stopped first, so a failed check below leaves no server running.
  await admin?.ctx.close()
  skirl?.stop()
  expect(admin?.problems ?? [], 'console errors').toEqual([])
})

test('Overview and Diagnostics say the same, and the devices check has its card', async () => {
  const p = admin.page
  // A fresh admin with no device: the devices check warns.
  await p.goto('/admin/diagnostics')
  await expect(p.locator('.page-sub')).toContainText('server check needs attention: Devices.', { timeout: 15_000 })
  const devices = p.locator('.diag-card').filter({ hasText: 'Devices' })
  await expect(devices).toContainText('1 person not receiving')
  await devices.getByRole('button', { name: 'What to do' }).click()
  await expect(p.getByRole('region', { name: 'Devices: what to do' })).toContainText('Some people are not receiving')
  // Nothing published yet: not a problem, said plainly (docs/specs/T4.md, item 5).
  const deliveries = p.locator('.diag-card').filter({ hasText: 'Deliveries' })
  await expect(deliveries).toContainText('Nothing to send')
  await expect(deliveries).toContainText('nothing published in the last 24 hours')
  await expect(deliveries.getByRole('button', { name: 'What to do' })).toHaveCount(0)
  const headline = (await p.locator('.page-sub').innerText()).replace(/\s+/g, ' ')

  await p.goto('/admin/overview')
  const line = p.locator('.overview-diag')
  await expect(line).toContainText('Checked')
  const said = (await line.innerText()).replace(/\s+/g, ' ').replace(/ Checked .*$/, '')
  expect(said).toContain('1 server check needs attention: Devices.')
  expect(headline.startsWith(said), `Overview: "${said}"\nDiagnostics: "${headline}"`).toBe(true)
})

test('turning proxy mode off asks first, saying how many are signed in', async ({ browser }) => {
  const p = admin.page
  expect((await p.request.put('/api/v1/setup/proxy', { data: { enabled: true, trusted: ['127.0.0.1'] } })).status()).toBe(200)
  // Someone else signed in, in a browser of their own.
  expect((await p.request.post('/api/v1/users', { data: MEMBER })).status()).toBe(201)
  const kim = await browser.newContext({ baseURL: ORIGIN })
  expect((await kim.request.post('/api/v1/auth/login', { data: MEMBER })).status()).toBe(200)
  const proxyOn = async () => ((await (await p.request.get('/api/v1/setup/state')).json()) as { settings: { proxy_enabled: { value: boolean } } }).settings.proxy_enabled.value

  await p.goto('/admin/diagnostics')
  const form = p.locator('form').filter({ has: p.getByText('Skirl is behind a reverse proxy') })
  await form.getByLabel(/Skirl is behind a reverse proxy/).uncheck()
  await form.getByRole('button', { name: 'Save proxy settings' }).click()
  const note = form.getByRole('note')
  await expect(note).toContainText('2 people are signed in now.')
  await expect(note).toContainText('they will have to sign in again')
  expect(await proxyOn()).toBe(true) // nothing saved yet
  await form.getByRole('button', { name: 'Cancel' }).click()
  await expect(note).toHaveCount(0)
  expect(await proxyOn()).toBe(true)

  await form.getByRole('button', { name: 'Save proxy settings' }).click()
  await form.getByRole('button', { name: 'Sign them out and save' }).click()
  await expect(form.getByRole('status')).toHaveText('Saved; it applies to the next request.')
  expect(await proxyOn()).toBe(false)
  // Trusting a proxy again signs nobody out: it saves straight away.
  await form.getByLabel(/Skirl is behind a reverse proxy/).check()
  await form.getByRole('button', { name: 'Save proxy settings' }).click()
  await expect.poll(proxyOn).toBe(true)
  await expect(form.getByRole('note')).toHaveCount(0)
  await kim.close()
})
