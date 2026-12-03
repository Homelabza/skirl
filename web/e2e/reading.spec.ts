// SPDX-License-Identifier: AGPL-3.0-only

// docs/specs/T3.md, items 5 to 7, in a browser against a Skirl of its own:
// a message opened from its link (where a notification takes you) is read,
// on this device and on the others; Delete in a message's menu removes it
// for everyone; a search that is too long says so beside the box.

import { type Browser, type BrowserContext, type Page, request as apiRequest } from '@playwright/test'
import { startSkirl } from './firstload.ts'
import { expect, row, test, watch } from './helpers.ts'
import { SETUP_HEADERS } from './setupToken.ts'

const PORT = Number(process.env.SKIRL_E2E_READING_PORT ?? 18840)
const ORIGIN = `http://127.0.0.1:${PORT}`
const ADMIN = { username: 'reader', password: 'reader-not-a-real-password' }
const MEMBER = { username: 'lee', password: 'lee-not-a-real-password' }
const TOPIC = 'reading'

let skirl: { stop: () => void }
/** The admin twice: this computer, and "another device" of the same person. */
let here: { ctx: BrowserContext; page: Page; problems: string[] }
let there: { ctx: BrowserContext; page: Page; problems: string[] }

test.describe.configure({ mode: 'serial' })

async function signedIn(browser: Browser, user = ADMIN) {
  const ctx = await browser.newContext({ baseURL: ORIGIN })
  const problems = await watch(ctx)
  const page = await ctx.newPage()
  expect((await page.request.post('/api/v1/auth/login', { data: user })).status()).toBe(200)
  return { ctx, page, problems }
}

/** Publishes as the admin (the composer's route) and returns the id. */
async function publish(title: string, message = 'x'): Promise<string> {
  const res = await here.page.request.post('/api/v1/messages', { data: { topic: TOPIC, title, message } })
  expect(res.status()).toBe(200)
  return ((await res.json()) as { id: string }).id
}

async function readState(p: Page, id: string): Promise<boolean | number> {
  const res = await p.request.get(`/api/v1/messages/${id}`)
  if (res.status() !== 200) return res.status()
  return ((await res.json()) as { read: boolean }).read
}

/** Opens a page and waits for its event stream, so live changes reach it. */
async function openLive(p: Page, path: string) {
  const stream = p.waitForResponse((r) => r.url().endsWith('/api/v1/events'))
  await p.goto(path)
  await stream
}

test.beforeAll(async ({ browser }) => {
  skirl = await startSkirl(PORT, 'reading')
  const api = await apiRequest.newContext({ baseURL: ORIGIN })
  expect((await api.post('/api/v1/setup/admin', { data: { ...ADMIN, display_name: 'Reader' }, headers: SETUP_HEADERS })).status()).toBe(201)
  await api.dispose()
  here = await signedIn(browser)
  there = await signedIn(browser)
  expect((await here.page.request.post('/api/v1/topics', { data: { name: TOPIC } })).status()).toBe(201)
})

test.afterAll(async () => {
  // Stopped first, so a failed check below leaves no server running.
  await here?.ctx.close()
  await there?.ctx.close()
  skirl?.stop()
  expect(here?.problems ?? [], 'this browser: console errors').toEqual([])
  expect(there?.problems ?? [], 'the other browser: console errors').toEqual([])
})

test('a message opened from its link is read, here and on the other device', async () => {
  const title = 'Opened from its link'
  const id = await publish(title)
  // Unread to start with, on both.
  expect(await readState(here.page, id)).toBe(false)
  await openLive(there.page, '/inbox')
  await expect(row(there.page, title)).toHaveClass(/is-unread/)

  // A notification opens /m/<id>: the message, opened, in its topic.
  await here.page.goto(`/m/${id}`)
  await expect(here.page).toHaveURL(new RegExp(`/topics/${TOPIC}$`))
  const r = row(here.page, title)
  await expect(r).toHaveClass(/is-expanded/)
  await expect(r).toHaveClass(/is-read/)
  await expect.poll(() => readState(here.page, id)).toBe(true)
  // The other device hears it on its stream.
  await expect(row(there.page, title)).toHaveClass(/is-read/)
  await expect(there.page.getByRole('link', { name: /^Inbox/ })).not.toContainText(/\d/)
})

test('a linked message from further back is read too', async () => {
  const title = 'Linked, further back'
  const id = await publish(title)
  // More than a page of newer messages: the link shows it on its own.
  for (let i = 0; i < 51; i++) await publish(`Newer ${i}`)
  expect(await readState(here.page, id)).toBe(false)
  await here.page.goto(`/m/${id}`)
  const linked = here.page.getByRole('region', { name: 'Linked message' })
  await expect(linked.locator('article.row')).toHaveClass(/is-read/)
  await expect.poll(() => readState(here.page, id)).toBe(true)
  await here.page.request.post('/api/v1/messages/read-all', { data: { topic: TOPIC, through: 1_000_000 } })
})

test('Mark unread on an opened message stays unread', async () => {
  const title = 'Marked unread again'
  const id = await publish(title)
  await here.page.goto(`/m/${id}`)
  const r = row(here.page, title)
  await expect(r).toHaveClass(/is-read/)
  await r.getByRole('button', { name: 'More actions' }).click()
  await here.page.getByRole('menuitem', { name: 'Mark unread' }).click()
  await expect(r).toHaveClass(/is-unread/)
  await expect.poll(() => readState(here.page, id)).toBe(false)
  await here.page.waitForTimeout(500)
  expect(await readState(here.page, id)).toBe(false)
})

test('Delete in the menu asks, then removes the message for everyone', async () => {
  const title = 'To be deleted'
  const id = await publish(title)
  await openLive(there.page, `/topics/${TOPIC}`)
  await expect(row(there.page, title)).toBeVisible()

  await here.page.goto(`/topics/${TOPIC}`)
  const r = row(here.page, title)
  await r.getByRole('button', { name: new RegExp(title) }).click()
  await r.getByRole('button', { name: 'More actions' }).click()
  await here.page.getByRole('menuitem', { name: 'Delete' }).click()
  const dialog = here.page.getByRole('alertdialog')
  await expect(dialog).toContainText('Delete this message?')
  await expect(dialog).toContainText('removed for everyone')
  // Cancel: nothing happens.
  await dialog.getByRole('button', { name: 'Cancel' }).click()
  await expect(dialog).toBeHidden()
  expect(await readState(here.page, id)).not.toBe(404)

  await r.getByRole('button', { name: 'More actions' }).click()
  await here.page.getByRole('menuitem', { name: 'Delete' }).click()
  await here.page.getByRole('alertdialog').getByRole('button', { name: 'Delete' }).click()
  // The dialog closes once the server has deleted it. While it is open the
  // page behind it is hidden from the accessibility tree, so the row (found
  // by its heading's role) would count 0 before the delete had been sent.
  await expect(here.page.getByRole('alertdialog')).toBeHidden()
  await expect(row(here.page, title)).toHaveCount(0)
  expect(await readState(here.page, id)).toBe(404)
  // Gone on the other device too, without a reload.
  await expect(row(there.page, title)).toHaveCount(0)
})

test('someone who may only read the topic gets no Delete', async ({ browser }) => {
  expect((await here.page.request.post('/api/v1/users', { data: MEMBER })).status()).toBe(201)
  expect((await here.page.request.put(`/api/v1/topics/${TOPIC}/access/${MEMBER.username}`, { data: { can_read: true, can_publish: false } })).status()).toBe(200)
  const title = 'Only to read'
  await publish(title)
  const lee = await signedIn(browser, MEMBER)
  await lee.page.goto(`/topics/${TOPIC}`)
  const r = row(lee.page, title)
  await r.getByRole('button', { name: new RegExp(title) }).click()
  await r.getByRole('button', { name: 'More actions' }).click()
  await expect(lee.page.getByRole('menuitem', { name: 'Mark unread' })).toBeVisible()
  await expect(lee.page.getByRole('menuitem', { name: 'Delete' })).toHaveCount(0)
  expect(lee.problems).toEqual([])
  await lee.ctx.close()
})

// SEC2, AUTHZ2: a message belongs to its sender.
test('someone who may send gets Delete for what they sent, not for what others sent', async ({ browser }) => {
  expect((await here.page.request.put(`/api/v1/topics/${TOPIC}/access/${MEMBER.username}`, { data: { can_read: true, can_publish: true } })).status()).toBe(200)
  await publish('Sent by the admin')
  const lee = await signedIn(browser, MEMBER)
  expect((await lee.page.request.post('/api/v1/messages', { data: { topic: TOPIC, title: 'Sent by lee', message: 'x' } })).status()).toBe(200)
  await lee.page.goto(`/topics/${TOPIC}`)
  const theirs = row(lee.page, 'Sent by the admin')
  await theirs.getByRole('button', { name: /Sent by the admin/ }).click()
  await theirs.getByRole('button', { name: 'More actions' }).click()
  await expect(lee.page.getByRole('menuitem', { name: 'Mark unread' })).toBeVisible()
  await expect(lee.page.getByRole('menuitem', { name: 'Delete' })).toHaveCount(0)
  await lee.page.keyboard.press('Escape')
  const mine = row(lee.page, 'Sent by lee')
  await mine.getByRole('button', { name: /Sent by lee/ }).click()
  await mine.getByRole('button', { name: 'More actions' }).click()
  await lee.page.getByRole('menuitem', { name: 'Delete' }).click()
  await lee.page.getByRole('alertdialog').getByRole('button', { name: 'Delete' }).click()
  await expect(row(lee.page, 'Sent by lee')).toHaveCount(0)
  await expect(row(lee.page, 'Sent by the admin')).toBeVisible()
  expect(lee.problems).toEqual([])
  await lee.ctx.close()
})

test('a search over 8 words or 200 bytes says so beside the box, and asks nothing', async () => {
  const asked: string[] = []
  here.page.on('request', (req) => {
    const u = new URL(req.url())
    if (u.pathname === '/api/v1/messages' && u.searchParams.has('q')) asked.push(u.searchParams.get('q') ?? '')
  })
  await publish('Found by the lighthouse search')
  await here.page.goto('/search')
  // The search box in view: the sidebar's on a wide screen, the page's on a phone.
  const form = here.page.getByRole('search')
  const box = form.getByRole('searchbox', { name: 'Search' })
  await box.fill('one two three four five six seven eight nine')
  await expect(form.getByText('Search for up to 8 words.')).toBeVisible()
  await expect(box).toHaveAttribute('aria-invalid', 'true')
  await expect(here.page.getByText('Messages could not be loaded.')).toHaveCount(0)
  await expect(here.page.getByText('Shorten the search to see what matches.')).toBeVisible()
  await box.fill('x'.repeat(201))
  await expect(form.getByText('Search for up to 200 bytes of text.')).toBeVisible()
  await here.page.waitForTimeout(500)
  expect(asked.filter((q) => q.split(/\s+/).length > 8 || new TextEncoder().encode(q).length > 200)).toEqual([])
  // Back within the limits: it searches.
  await box.fill('lighthouse')
  await expect(form.getByText('Search for up to')).toHaveCount(0)
  await expect.poll(() => asked.includes('lighthouse')).toBe(true)
  await expect(row(here.page, 'Found by the lighthouse search')).toBeVisible()

  // On a phone the page's own box says it.
  await here.page.setViewportSize({ width: 390, height: 844 })
  await here.page.goto(`/search?q=${encodeURIComponent('a b c d e f g h i')}`)
  const phone = here.page.getByRole('search')
  await expect(phone.getByRole('searchbox', { name: 'Search' })).toHaveValue('a b c d e f g h i')
  await expect(phone.getByText('Search for up to 8 words.')).toBeVisible()
  await here.page.waitForTimeout(500)
  expect(asked).not.toContain('a b c d e f g h i')
  await here.page.setViewportSize({ width: 1280, height: 720 })
})
