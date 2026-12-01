// SPDX-License-Identifier: AGPL-3.0-only

// docs/specs/T1b.md, section 2: "Listen for a real message", in a browser,
// against a Skirl of its own. For five payloads of the generic corpus
// (internal/tmpl/testdata/generic), an admin listens on a topic, the tool's
// body arrives, the admin clicks its values (no template text typed), saves,
// and the next real payload arrives formatted. What was caught is gone once
// the template is saved; with capture off nothing is kept. Saving over a
// template there already asks first, here and in Admin → Templates.

import { readFileSync } from 'node:fs'
import { type APIRequestContext, request as apiRequest, type Page } from '@playwright/test'
import { startSkirl } from './firstload.ts'
import { expect, test } from './helpers.ts'
import { SETUP_HEADERS } from './setupToken.ts'

const PORT = Number(process.env.SKIRL_E2E_CAPTURE_PORT ?? 18570)
const ORIGIN = `http://127.0.0.1:${PORT}`
const ADMIN = { username: 'listener', password: 'listener-not-a-real-password' }

type Corpus = { tool: string; content_type: string; body: unknown }
const corpus = (file: string) => JSON.parse(readFileSync(`../internal/tmpl/testdata/generic/${file}`, 'utf8')) as Corpus

/** What to click: a path as the tree names it, and what it is; the levels for a priority's values. */
type Pick = { path: string; as: 'Title' | 'Message' | 'Priority' | 'Link'; levels?: Record<string, string> }
type Case = { file: string; picks: Pick[]; want: { title: string; message: string; priority: number; click?: string } }

const CASES: Case[] = [
  {
    file: 'healthchecks-down.json',
    picks: [
      { path: 'check.name', as: 'Title' },
      { path: 'check.desc', as: 'Message' },
      { path: 'check.status', as: 'Priority', levels: { down: '5' } },
    ],
    want: { title: 'Database Backup', message: 'Runs ~/db-backup.sh', priority: 5 },
  },
  {
    file: 'netdata-alert-critical.json',
    picks: [
      { path: 'alert', as: 'Title' },
      { path: 'message', as: 'Message' },
      { path: 'info', as: 'Message' },
      { path: 'severity', as: 'Priority', levels: { critical: '5' } },
      { path: 'alert_url', as: 'Link' },
    ],
    want: {
      title: 'disk_space_usage',
      message: 'Critical alert on pve01: disk_space_usage = 96.2%\nTotal space utilization of disk /',
      priority: 5,
      click: 'https://app.netdata.cloud/spaces/homelab/rooms/all-nodes/alerts/disk_space_usage',
    },
  },
  {
    file: 'docker-hub-push.json',
    picks: [
      { path: 'repository.repo_name', as: 'Title' },
      { path: 'push_data.tag', as: 'Message' },
      { path: 'push_data.pusher', as: 'Message' },
      { path: 'repository.repo_url', as: 'Link' },
    ],
    want: { title: 'exampleuser/testhook', message: 'latest\ntrustedbuilder', priority: 3, click: 'https://registry.hub.docker.com/u/exampleuser/testhook/' },
  },
  {
    file: 'pagerduty-incident-priority-updated.json',
    picks: [
      { path: 'event.data.title', as: 'Title' },
      { path: 'event.event_type', as: 'Message' },
      { path: 'event.data.urgency', as: 'Priority', levels: { high: '4' } },
    ],
    want: { title: 'A little bump in the road', message: 'incident.priority_updated', priority: 4 },
  },
  {
    file: 'jellyseerr-media-available.json',
    picks: [
      { path: 'event', as: 'Title' },
      { path: 'subject', as: 'Message' },
      { path: 'notification_type', as: 'Priority', levels: { MEDIA_AVAILABLE: '2' } },
    ],
    want: { title: 'Movie Request Now Available', message: 'The Matrix (1999)', priority: 2 },
  },
]

let skirl: { stop: () => void }
let admin: APIRequestContext
let token = ''

test.describe.configure({ mode: 'serial' })

test.beforeAll(async () => {
  skirl = await startSkirl(PORT, 'capture')
  admin = await apiRequest.newContext({ baseURL: ORIGIN })
  expect((await admin.post('/api/v1/setup/admin', { data: ADMIN, headers: SETUP_HEADERS })).status()).toBe(201)
  const res = await admin.post('/api/v1/tokens', { data: { name: 'tools', topic: '', can_read: false, can_publish: true } })
  token = ((await res.json()) as { token: string }).token
})

test.afterAll(async () => {
  await admin?.dispose()
  skirl?.stop()
})

/** Sends a corpus body to a topic's address as the tool would. */
async function send(url: string, c: Corpus) {
  const res = await fetch(url, { method: 'POST', headers: { Authorization: `Bearer ${token}`, 'Content-Type': c.content_type || 'application/json' }, body: JSON.stringify(c.body) })
  expect(res.status, `${c.tool}: ${await res.clone().text()}`).toBe(200)
}

async function newest(topic: string) {
  const res = await admin.get(`/api/v1/messages?topic=${topic}`)
  return ((await res.json()) as { messages: { title?: string; message: string; priority?: number; click?: string }[] }).messages[0]
}

/** Clicks a value in the tree, then what it is. */
async function pick(page: Page, p: Pick) {
  const esc = p.path.replace(/[.[\]]/g, (m) => `\\${m}`)
  await page.getByRole('button', { name: new RegExp(`^${esc}: `) }).click()
  await page.getByRole('group', { name: `Use ${p.path} as` }).getByRole('button', { name: p.as, exact: true }).click()
  for (const [value, level] of Object.entries(p.levels ?? {})) {
    await page.locator('.capture-level').filter({ has: page.locator('.mono', { hasText: new RegExp(`^${value}$`) }) }).getByRole('combobox').selectOption(level)
  }
}

for (const [i, c] of CASES.entries()) {
  test(`${c.file}: listen, click, save; the next one arrives formatted`, async ({ browser }) => {
    const payload = corpus(c.file)
    const topic = `cap-${i}`
    expect((await admin.post('/api/v1/topics', { data: { name: topic } })).status()).toBe(201)
    const ctx = await browser.newContext({ baseURL: ORIGIN })
    const page = await ctx.newPage()
    expect((await page.request.post('/api/v1/auth/login', { data: ADMIN })).status()).toBe(200)

    // Capture off: what is sent is not kept.
    await send(`${ORIGIN}/${topic}?template=generic`, payload)
    const off = (await (await admin.get(`/api/v1/topics/${topic}/capture`)).json()) as { listening_until: number; bodies: unknown[] }
    expect(off).toMatchObject({ listening_until: 0, bodies: [] })

    await page.goto(`/topics/${topic}?tab=send`)
    await page.getByRole('button', { name: 'Any webhook', exact: true }).click()
    await page.getByRole('button', { name: 'Listen for a real message' }).click()
    await expect(page.getByText(/Listening until .*0 of 5 caught/)).toBeVisible()
    await send(`${ORIGIN}/${topic}?template=generic`, payload)
    await expect(page.getByText(/1 of 5 caught/)).toBeVisible()

    for (const p of c.picks) await pick(page, p)
    const preview = page.getByRole('region', { name: 'As it will arrive' })
    await expect(preview.locator('.tpl-card-title')).toContainText(c.want.title)

    await page.getByLabel('Template name').fill(topic)
    await page.getByRole('button', { name: 'Save as template' }).click()
    await expect(page.getByText(`Saved as ${topic}`)).toBeVisible()
    // The sender's address now names it, and what was caught is forgotten.
    const url = page.locator('.send-field').filter({ hasText: 'URL' }).locator('dd .mono')
    await expect(url).toHaveText(new RegExp(`/${topic}\\?template=${topic}$`))
    const after = (await (await admin.get(`/api/v1/topics/${topic}/capture`)).json()) as { bodies: unknown[] }
    expect(after.bodies).toEqual([])

    await send((await url.textContent()) ?? '', payload)
    await expect.poll(async () => (await newest(topic))?.title).toBe(c.want.title)
    const m = await newest(topic)
    expect(m.message).toBe(c.want.message)
    expect(m.priority ?? 3).toBe(c.want.priority)
    if (c.want.click) expect(m.click).toBe(c.want.click)
    await ctx.close()
  })
}

// docs/specs/T3.md, D11: saving over a template there already asks first and
// says which kind it replaces; the bodies kept are the most recent.
test('saving over a template asks first; the newest five are kept', async ({ browser }) => {
  const payload = corpus('healthchecks-down.json')
  const topic = 'cap-over'
  expect((await admin.post('/api/v1/topics', { data: { name: topic } })).status()).toBe(201)
  expect((await admin.put('/api/v1/admin/templates/cap-saved', { data: { message: 'x' } })).status()).toBe(201)
  const ctx = await browser.newContext({ baseURL: ORIGIN })
  const page = await ctx.newPage()
  expect((await page.request.post('/api/v1/auth/login', { data: ADMIN })).status()).toBe(200)
  await page.goto(`/topics/${topic}?tab=send`)
  await page.getByRole('button', { name: 'Any webhook', exact: true }).click()
  await page.getByRole('button', { name: 'Listen for a real message' }).click()
  for (let i = 1; i <= 6; i++) await send(`${ORIGIN}/${topic}?template=generic`, { ...payload, body: { ...(payload.body as object), n: i } })
  await expect(page.getByText(/5 of 5 caught: a new one replaces the oldest/)).toBeVisible()
  const kept = (await (await admin.get(`/api/v1/topics/${topic}/capture`)).json()) as { bodies: { body: string }[] }
  expect(kept.bodies.map((b) => (JSON.parse(b.body) as { n: number }).n)).toEqual([2, 3, 4, 5, 6])
  await pick(page, { path: 'check.name', as: 'Title' })

  const name = page.getByLabel('Template name')
  const save = page.getByRole('button', { name: 'Save as template' })
  // A saved template: asked, and nothing is saved when the answer is no.
  await name.fill('cap-saved')
  await save.click()
  await expect(page.getByRole('group', { name: 'Replace cap-saved?' })).toContainText('A template saved here is already called cap-saved.')
  await page.getByRole('group', { name: /^Replace / }).getByRole('button', { name: 'Cancel' }).click()
  expect(((await (await admin.get('/api/v1/admin/templates')).json()) as { templates: { name: string; message: string | null }[] }).templates.find((t) => t.name === 'cap-saved')?.message).toBe('x')
  // Another name for a built-in: never a template's name.
  await name.fill('auto')
  await save.click()
  await expect(page.getByRole('group', { name: 'Name not allowed' })).toContainText('auto is another name for the built-in generic')
  // A built-in: asked, then replaced.
  await name.fill('github')
  await save.click()
  await expect(page.getByRole('group', { name: 'Replace github?' })).toContainText('github is a built-in template.')
  await page.getByRole('button', { name: 'Replace github' }).click()
  await expect(page.getByText('Saved as github')).toBeVisible()
  expect((await admin.delete('/api/v1/admin/templates/github')).status()).toBe(204)
  await ctx.close()
})

// docs/specs/T4.md, items 3 and 4: Admin → Templates → New template follows
// the same rule: over a template there already it asks first, saying what
// it replaces; auto and forgejo are refused as "new" is. Saving a template
// under its own name, or Customise under the built-in's, does not ask.
test('New template asks before saving over a template, and refuses auto and forgejo', async ({ browser }) => {
  expect((await admin.put('/api/v1/admin/templates/tpl-kept', { data: { message: 'kept' } })).status()).toBe(201)
  expect((await admin.put('/api/v1/admin/templates/gitea', { data: { message: 'our gitea' } })).status()).toBe(201)
  const message = async (n: string) =>
    ((await (await admin.get('/api/v1/admin/templates')).json()) as { templates: { name: string; custom: boolean; message: string | null }[] }).templates.find(
      (t) => t.custom && t.name === n,
    )?.message
  const ctx = await browser.newContext({ baseURL: ORIGIN })
  const page = await ctx.newPage()
  expect((await page.request.post('/api/v1/auth/login', { data: ADMIN })).status()).toBe(200)
  await page.goto('/admin/templates')
  await page.getByRole('button', { name: 'New template' }).click()
  const ed = page.getByRole('form', { name: 'Template new' })
  const name = ed.getByLabel('Name', { exact: true })
  const save = ed.getByRole('button', { name: 'Save', exact: true })
  await ed.getByLabel('Message', { exact: true }).fill('new text')

  // A saved template: asked, and nothing is saved when the answer is no.
  await name.fill('tpl-kept')
  await save.click()
  await expect(ed.getByRole('group', { name: 'Replace tpl-kept?' })).toContainText('A template saved here is already called tpl-kept.')
  await ed.getByRole('group', { name: /^Replace / }).getByRole('button', { name: 'Cancel' }).click()
  await expect(page).toHaveURL(/\/admin\/templates\/new$/)
  expect(await message('tpl-kept')).toBe('kept')
  // This server's copy of a built-in, and a built-in: each says so.
  await name.fill('gitea')
  await save.click()
  await expect(ed.getByRole('group', { name: 'Replace gitea?' })).toContainText('This server already has its own gitea, in place of the built-in.')
  await name.fill('github')
  await expect(ed.getByRole('group', { name: 'Replace gitea?' })).toHaveCount(0)
  await save.click()
  await expect(ed.getByRole('group', { name: 'Replace github?' })).toContainText('github is a built-in template.')
  // The other names of built-ins are refused as "new" is: said under Name, Save off.
  for (const [n, why] of [
    ['new', '“new” is taken by the page for a new template; pick another name.'],
    ['auto', '“auto” is another name for the built-in generic; pick another name, or generic to replace it.'],
    ['forgejo', '“forgejo” is another name for the built-in gitea; pick another name, or gitea to replace it.'],
  ]) {
    await name.fill(n)
    await expect(ed.getByText(why)).toBeVisible()
    await expect(save).toBeDisabled()
  }
  // Replacing, once asked.
  await name.fill('tpl-kept')
  await save.click()
  await ed.getByRole('button', { name: 'Replace tpl-kept' }).click()
  await expect(page).toHaveURL(/\/admin\/templates\/tpl-kept$/)
  await expect(page.getByText('Saved. In force now.')).toBeVisible()
  expect(await message('tpl-kept')).toBe('new text')

  // Saved again under its own name: no question.
  const kept = page.getByRole('form', { name: 'Template tpl-kept' })
  await kept.getByLabel('Message', { exact: true }).fill('edited')
  await kept.getByRole('button', { name: 'Save', exact: true }).click()
  await expect.poll(() => message('tpl-kept')).toBe('edited')
  await expect(page.getByRole('group', { name: /^Replace / })).toHaveCount(0)
  // Customise saves the copy under the built-in's name without asking
  // again; its Save waits for a change, as every Save does.
  await page.goto('/admin/templates/slack')
  await page.getByRole('button', { name: 'Customise' }).click()
  const copy = page.getByRole('form', { name: 'Template slack' })
  await expect(copy.getByRole('button', { name: 'Save', exact: true })).toBeDisabled()
  await copy.getByLabel('Message', { exact: true }).fill('our slack')
  await copy.getByRole('button', { name: 'Save', exact: true }).click()
  await expect.poll(() => message('slack')).toBe('our slack')
  await expect(page.getByRole('group', { name: /^Replace / })).toHaveCount(0)
  for (const n of ['tpl-kept', 'gitea', 'slack']) expect((await admin.delete(`/api/v1/admin/templates/${n}`)).status()).toBe(204)
  await ctx.close()
})
