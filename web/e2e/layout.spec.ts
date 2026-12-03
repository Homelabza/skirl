// SPDX-License-Identifier: AGPL-3.0-only

// docs/specs/T1a-ui.md, section 5: every route of web/src/router.tsx at
// 1280, 1440 and 1920 wide and at phone width, in both themes, against a
// Skirl of its own. It fails when anything scrolls sideways or spills out
// of its box, a field is narrower than 160 px on a desktop, a page's body
// does not start at its title's left edge, one block (a header line, a
// paragraph, a list item, a cell) has two links with the same text, the
// page's own text has two "Learn more" or a part of it two to one place, or the
// sidebar's rows lose their rhythm (with 0, 1 and 30 topics, scrolled or
// not), or a form control's boundary or focus indicator is under 3:1
// against what is behind it (WCAG 2.2 SC 1.4.11; e2e/contrastChecks.ts
// says how it is measured). Templates opens a built-in and a new template;
// the new pages pass axe; every template preview shows its result when its
// page opens; every destructive confirmation on every route has a way back
// that changes nothing (e2e/confirmChecks.ts). Screenshots of the four
// screens go to e2e-results/screenshots/t1a-ui-*.png.

import { readdirSync, readFileSync, writeFileSync } from 'node:fs'
import { type Browser, request as apiRequest, type Locator, type Page } from '@playwright/test'
import { adminProblems } from './adminChecks.ts'
import { alikeProblems } from './alikeChecks.ts'
import { codeBoxProblems } from './codeBoxes.ts'
import { walkConfirmations } from './confirmChecks.ts'
import { contrastProblems } from './contrastChecks.ts'
import { copyButtonProblems } from './copyButtons.ts'
import { deviceCountProblems } from './deviceCount.ts'
import { emojiProblems } from './emojiChecks.ts'
import { emptySpaceProblems } from './emptySpace.ts'
import { startSkirl } from './firstload.ts'
import { groupButtonProblems } from './groupButtons.ts'
import { headerEdgeProblems } from './headerEdges.ts'
import { movedWhenLoaded } from './heldChunk.ts'
import { axe, expect, test, watch } from './helpers.ts'
import { GO_STYLE_TIME } from '../src/lib/duration.ts'
import { helpProblems } from './helpChecks.ts'
import { bannersShown } from './inboxBanners.ts'
import { layoutProblems, sidebarProblems } from './layoutChecks.ts'
import { notFoundProblems } from './notFoundChecks.ts'
import { phoneLinkProblems } from './phoneLinkChecks.ts'
import { printsBoxProblems } from './printsBoxes.ts'
import { saveProblems } from './saveButtons.ts'
import { SETUP_HEADERS } from './setupToken.ts'
import { heldSpinners } from './spinners.ts'
import { goStyleTimes } from './timeText.ts'

const PORT = Number(process.env.SKIRL_E2E_LAYOUT_PORT ?? 18560)
const ORIGIN = `http://127.0.0.1:${PORT}`
const ADMIN = { username: 'layout', password: 'layout-not-a-real-password' }
const MEMBERS = { none: 0, one: 1, many: 30 } as const
const memberPassword = (name: string) => `${name}-not-a-real-password`
const SHOTS = 'e2e-results/screenshots'
const THEMES = ['dark', 'light'] as const
const WIDTHS = [
  { width: 1280, height: 900, desktop: true },
  { width: 1440, height: 960, desktop: true },
  { width: 1920, height: 1080, desktop: true },
  { width: 390, height: 844, desktop: false },
] as const
const HELP = readdirSync(new URL('../../docs/help', import.meta.url))
  .filter((f) => f.endsWith('.md'))
  .map((f) => f.replace(/\.md$/, ''))

let skirl: { stop: () => void }
let messageId = ''
/** The server under test groups repeats (RC7: a topic says how it groups). */
let serverGroups = false

/** Every route of web/src/router.tsx, signed in as the admin; the first for /m/:id is filled in once a message exists. */
function routes(): string[] {
  return [
    '/inbox',
    '/inbox?filter=urgent',
    '/topics',
    '/topics/alerts-uptime',
    '/topics/alerts-uptime?tab=send',
    '/topics/alerts-uptime?tab=access',
    '/topics/alerts-uptime?tab=settings',
    // A sender's values with Copy, the topic's name long enough to wrap on a phone.
    '/topics/layout-01-a-longer-topic-name?tab=send&sender=uptime-kuma',
    '/search?q=disk',
    '/settings',
    '/settings/notifications',
    '/settings/quiet-hours',
    '/settings/devices',
    '/settings/tokens',
    '/settings/password',
    '/connect',
    '/connect?sender=curl',
    // Step 3 for a sender with short steps: the card no taller than they are.
    '/connect?sender=curl&topic=backups',
    '/connect?sender=grafana&topic=alerts-uptime',
    // T1b: Any webhook, with a body caught for the template builder.
    '/connect?sender=webhook&topic=alerts-uptime',
    // T1b: Wazuh's steps, with the whole integration to paste and the level picker.
    '/connect?sender=wazuh&topic=alerts-uptime',
    // T1c: the Docker companion's two compose files, the check and its output.
    '/connect?sender=docker&topic=alerts-uptime',
    '/help',
    ...HELP.map((p) => `/help/${p}`),
    // Help's search results (docs/specs/T2.md, section 5).
    '/help?q=restart',
    `/m/${messageId}`,
    '/setup',
    '/admin/overview',
    '/admin/people',
    '/admin/topics',
    '/admin/tokens',
    '/admin/log',
    // Where Diagnostics' failed deliveries link goes.
    '/admin/log?status=failed&device=1',
    '/admin/diagnostics',
    '/admin/templates',
    '/admin/templates/github',
    '/admin/templates/deploys',
    '/admin/templates/new?from=alertmanager',
    '/admin/templates/new',
    '/admin/settings',
    '/admin/settings/topics-and-people',
    '/admin/settings/attachments',
    '/admin/settings/scheduled',
    '/admin/settings/pictures',
    '/admin/settings/sign-in',
    '/admin/settings/https',
    '/admin/settings/rate-limits',
    '/no-such-page',
    '/topics/alerts-uptime/no-such-page',
    '/admin/no-such-page',
  ]
}
/** Without signing in. */
const SIGNED_OUT = ['/login', '/install']

test.describe.configure({ mode: 'serial' })

// A route added to the router without a visit here would go unchecked.
test('every route of web/src/router.tsx is visited', () => {
  const src = readFileSync(new URL('../src/router.tsx', import.meta.url), 'utf8')
  const visited = [...routes(), ...SIGNED_OUT].map((r) => r.replace(/[?#].*$/, ''))
  const declared = [...src.matchAll(/path: '([^']+)'/g)]
    .map((m) => m[1])
    // The admin console's sections are relative to /admin; / and /admin only redirect; * is /no-such-page.
    .filter((p) => !['/', '/admin', '*'].includes(p))
    .map((p) => (p.startsWith('/') ? p : `/admin/${p}`))
  expect(declared.length, 'paths read from router.tsx').toBeGreaterThan(20)
  const missing = declared.filter((p) => !visited.some((v) => new RegExp(`^${p.replace(/:[a-z]+/gi, '[^/]+')}$`).test(v)))
  expect(missing, 'routes of router.tsx the layout test does not visit').toEqual([])
})

test.beforeAll(async () => {
  skirl = await startSkirl(PORT, 'layout')
  const admin = await apiRequest.newContext({ baseURL: ORIGIN })
  expect((await admin.post('/api/v1/setup/admin', { data: { ...ADMIN, display_name: 'Layout' }, headers: SETUP_HEADERS })).status()).toBe(201)
  for (const t of ['alerts-uptime', 'backups', 'cameras', 'ci', 'nas', 'updates']) {
    expect((await admin.post('/api/v1/topics', { data: { name: t, visibility: 'public' } })).status()).toBe(201)
  }
  for (let i = 1; i <= 30; i++) {
    expect((await admin.post('/api/v1/topics', { data: { name: `layout-${String(i).padStart(2, '0')}-a-longer-topic-name`, visibility: 'public' } })).status()).toBe(201)
  }
  const sent = await admin.post('/api/v1/messages', { data: { topic: 'alerts-uptime', title: 'Mail server: SMTP port 25 not responding', message: '3 failed checks.', priority: 5 } })
  expect(sent.status()).toBe(200)
  // A repeat of it (RC7): a server that groups shows the two as one row, ×2.
  expect((await admin.post('/api/v1/messages', { data: { topic: 'alerts-uptime', title: 'Mail server: SMTP port 25 not responding', message: '5 failed checks.', priority: 5 } })).status()).toBe(200)
  serverGroups = 'grouping' in ((await (await admin.get('/api/v1/topics/alerts-uptime')).json()) as object)
  await admin.post('/api/v1/messages', { data: { topic: 'nas', title: 'Disk 3: reallocated sectors rising', message: 'SMART attribute 5 went from 8 to 24.', priority: 4 } })
  // Tagged heavy_check_mark, an emoji the emoji fonts draw black (emojiChecks.ts).
  await admin.post('/api/v1/messages', { data: { topic: 'backups', title: 'Nightly backup finished', message: 'pve-01 → offsite. 14 VMs, no errors.', tags: ['heavy_check_mark'] } })
  const tok = await admin.post('/api/v1/tokens', { data: { name: 'layout', topic: '', can_read: false, can_publish: true } })
  const token = ((await tok.json()) as { token: string }).token
  // An urgent message with two buttons, the first drawn as primary and the
  // second outlined in the urgent line: its own page (/m/:id) shows them.
  const urgent = await admin.post('/', {
    headers: { Authorization: `Bearer ${token}` },
    data: {
      topic: 'alerts-uptime',
      title: 'Mail server: still down after 10 minutes',
      message: '12 failed checks from 2 probes.',
      priority: 5,
      actions: [
        { action: 'view', label: 'Open in Uptime Kuma', url: 'https://uptime.example.com/dashboard/3' },
        { action: 'view', label: 'Status page', url: 'https://status.example.com/mail' },
      ],
    },
  })
  expect(urgent.status()).toBe(200)
  messageId = ((await urgent.json()) as { id: string }).id
  // A body caught on alerts-uptime, so Any webhook shows the template builder.
  expect((await admin.post('/api/v1/topics/alerts-uptime/capture')).status()).toBe(200)
  const caught = await admin.post('/alerts-uptime?template=generic', {
    headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
    data: { heartbeat: { status: 0, msg: 'Connection timed out after 48 s while connecting to mail.example.com on port 25' }, monitor: { name: 'Mail server', url: 'https://mail.example.com' } },
  })
  expect(caught.status()).toBe(200)
  // A template of this server's own, so both lists have something in them.
  expect((await admin.put('/api/v1/admin/templates/deploys', { data: { title: '{{ .app }} {{ .status }}', message: '{{ .commit }} by {{ .who }}' } })).status()).toBe(201)
  for (const [name, n] of Object.entries(MEMBERS)) {
    expect((await admin.post('/api/v1/users', { data: { username: name, password: memberPassword(name), display_name: name } })).status()).toBe(201)
    const m = await apiRequest.newContext({ baseURL: ORIGIN })
    expect((await m.post('/api/v1/auth/login', { data: { username: name, password: memberPassword(name) } })).status()).toBe(200)
    for (let i = 1; i <= n; i++) {
      expect((await m.put(`/api/v1/topics/layout-${String(i).padStart(2, '0')}-a-longer-topic-name/subscription`)).status()).toBeLessThan(300)
    }
    await m.dispose()
  }
  await admin.dispose()
})

test.afterAll(() => skirl?.stop())

async function themed(browser: Browser, theme: (typeof THEMES)[number], size: (typeof WIDTHS)[number], user?: { username: string; password: string }, more: { serviceWorkers?: 'block' } = {}) {
  const ctx = await browser.newContext({ baseURL: ORIGIN, viewport: { width: size.width, height: size.height }, colorScheme: theme, deviceScaleFactor: 1, ...more })
  await ctx.addInitScript((t) => {
    try {
      localStorage.setItem('skirl.theme', t)
    } catch {
      /* not the app's document */
    }
  }, theme)
  const problems = await watch(ctx)
  const page = await ctx.newPage()
  if (user) expect((await page.request.post('/api/v1/auth/login', { data: user })).status()).toBe(200)
  return { ctx, page, problems }
}

/** Opens a path and waits until its page has drawn: a title, nothing loading, the fonts in. */
async function open(page: Page, path: string) {
  await page.goto(path)
  await expect(page.locator('h1').first()).toBeVisible()
  await expect(page.getByText(/^Loading…$/)).toHaveCount(0)
  await page.evaluate(() => document.fonts.ready.then(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)))))
  await page.mouse.move(0, 0)
}

/**
 * The inbox's line under its title counts the topics that hold the unread
 * messages, as /api/v1/topics has them, not every topic subscribed (the
 * RC1 last pass, item 5); a phone shows the count alone.
 */
async function unreadLineAgrees(page: Page, desktop: boolean) {
  const topics = (await (await page.request.get('/api/v1/topics')).json()) as { subscribed: boolean; can_read: boolean; unread: number }[]
  const mine = topics.filter((t) => t.subscribed && t.can_read)
  const unread = mine.reduce((n, t) => n + t.unread, 0)
  const holding = mine.filter((t) => t.unread > 0).length
  expect(holding, 'topics holding unread messages').toBeGreaterThan(0)
  expect(holding, 'topics holding unread messages, fewer than those subscribed').toBeLessThan(mine.length)
  const where = holding === 1 ? 'in 1 topic' : `across ${holding} topics`
  await expect(page.locator('.page-sub').first()).toHaveText(desktop ? `${unread} unread ${where}` : `${unread} unread`, { useInnerText: true })
}

/** The controls the contrast check measured, by the test running (so a check that finds nothing to measure is noticed). */
const tally = { measured: 0, sampled: 0, emoji: 0 }

async function check(page: Page, where: string, desktop: boolean) {
  const found = [...(await page.evaluate(layoutProblems, { desktop })), ...(desktop ? await page.evaluate(sidebarProblems) : [])]
  found.push(...(await page.evaluate(alikeProblems)))
  // Every Copy drawn one way, no box much taller than its content, code
  // boxes naming their language as Help does, nothing in a header drawn past
  // its edges, and a group's buttons drawn alike.
  for (const more of [copyButtonProblems, emptySpaceProblems, codeBoxProblems, headerEdgeProblems, groupButtonProblems]) found.push(...(await page.evaluate(more)))
  // No time as Go writes it ("1m0s"), but on the help page of the template
  // functions, which read and write Go's forms as ntfy's do (tools/helpTimes.test.ts).
  if (!where.startsWith('/help/template-functions')) found.push(...(await page.evaluate(goStyleTimes, GO_STYLE_TIME.source)).map((t) => `a time as Go writes it, ${t}`))
  // A help page's tables, "It prints" boxes and headings (helpChecks.ts); every tag emoji, from its pixels (emojiChecks.ts).
  if (where.startsWith('/help')) found.push(...(await page.evaluate(helpProblems, { desktop })))
  const emoji = await emojiProblems(page)
  tally.emoji += emoji.measured
  const contrast = await contrastProblems(page)
  tally.measured += contrast.measured
  tally.sampled += contrast.sampled
  return [...found, ...emoji.problems, ...contrast.problems].map((p) => `${where}: ${p}`)
}

for (const theme of THEMES) {
  for (const size of WIDTHS) {
    test(`every route at ${size.width} px, ${theme}`, async ({ browser }) => {
      // Every route and every check on it, in one test: 21-23 s on CI's
      // runners before RC4's checks (Saves, the prints boxes, step 5, the
      // device count) added about a fifth, which Playwright's 30 s default
      // would no longer leave room for.
      test.setTimeout(90_000)
      const found: string[] = []
      Object.assign(tally, { measured: 0, sampled: 0, emoji: 0 })
      const { ctx, page, problems } = await themed(browser, theme, size, ADMIN)
      for (const path of routes()) {
        await open(page, path)
        found.push(...(await check(page, path, size.desktop)))
        // Every Save off until its form changes (e2e/saveButtons.ts).
        found.push(...(await saveProblems(page, path)))
        if (path === '/inbox') await unreadLineAgrees(page, size.desktop)
        if (path === '/inbox') await bannersShown(page)
        // RC7: the repeat sent above, one row ×2 on a server that groups, opened.
        if (path === '/inbox' && serverGroups) {
          const row = page.locator('article.row.is-group')
          await expect(row.locator('.row-count')).toHaveText('×2')
          await row.locator('.row-hit').click()
          await expect(row.locator('.group-item')).toHaveCount(1)
          found.push(...(await check(page, `${path}, a group of 2 opened`, size.desktop)))
        }
        // The connection test's spinners, held running; then step 5, which
        // has no QR code here: this server has no public address saved (e2e/phoneLinkChecks.ts).
        if (path === '/setup') {
          found.push(...(await heldSpinners(page)))
          found.push(...(await phoneLinkProblems(page, open, (p, where) => check(p, where, size.desktop))))
        }
        // A device this Skirl does not have (it has none): the filter says
        // so, never "Device 1" (the RC1 last pass, item 10).
        if (path.endsWith('device=1')) await expect(page.getByRole('button', { name: 'A removed device only ✕' })).toBeVisible()
        // The count beside Devices is its list's, a browser's report apart (e2e/deviceCount.ts).
        if (path === '/admin/diagnostics') found.push(...(await deviceCountProblems(page)))
        // The Send tab with Any webhook picked: the template builder, a body caught.
        if (path === '/topics/alerts-uptime?tab=send') {
          await page.getByRole('button', { name: 'Any webhook', exact: true }).click()
          await expect(page.getByRole('heading', { name: 'Listen for a real message' })).toBeVisible()
          await expect(page.getByRole('button', { name: /^heartbeat\.msg: / })).toBeVisible()
          await page.getByRole('button', { name: /^heartbeat\.status: / }).click()
          await page.getByRole('group', { name: /^Use heartbeat\.status as/ }).getByRole('button', { name: 'Priority' }).click()
          found.push(...(await check(page, `${path}, Any webhook`, size.desktop)))
        }
        // Templates: a built-in and a new template opened from the list,
        // as an admin does (each was opened below the list before T1a-ui).
        if (path === '/admin/templates') {
          await page.getByRole('region', { name: 'Built-in templates' }).getByText('github', { exact: true }).click()
          await expect(page.getByRole('form', { name: 'Template github' })).toBeVisible()
          found.push(...(await check(page, `${path}, github opened`, size.desktop)))
          await open(page, path)
          await page.getByLabel('Start from').selectOption('alertmanager')
          await page.getByRole('button', { name: 'New template' }).click()
          await page.getByRole('form', { name: 'Template new' }).getByLabel('Name', { exact: true }).fill('alerts-ops')
          found.push(...(await check(page, `${path}, a new template begun`, size.desktop)))
        }
        // A danger button, as Delete shows it before anything is deleted.
        if (path === '/admin/templates/deploys') {
          await page.getByRole('button', { name: 'Delete', exact: true }).click()
          await expect(page.getByRole('button', { name: 'Delete for good' })).toBeVisible()
          found.push(...(await check(page, `${path}, Delete pressed`, size.desktop)))
        }
      }
      // Overview beside Diagnostics (e2e/adminChecks.ts).
      found.push(...(await adminProblems(page, open)))
      // What each sender's commands print, in Connect and on the Send tab (e2e/printsBoxes.ts).
      found.push(...(await printsBoxProblems(page, open)))
      // One not-found page, as the admin, a member and signed out (e2e/notFoundChecks.ts).
      const checked = (p: Page, where: string) => check(p, where, size.desktop)
      found.push(...(await notFoundProblems(page, 'admin', open, checked)))
      await ctx.close()
      const member = await themed(browser, theme, size, { username: 'one', password: memberPassword('one') })
      found.push(...(await notFoundProblems(member.page, 'member', open, checked)))
      await member.ctx.close()
      problems.push(...member.problems)
      const out = await themed(browser, theme, size)
      for (const path of SIGNED_OUT) {
        await open(out.page, path)
        found.push(...(await check(out.page, `${path} (signed out)`, size.desktop)))
      }
      found.push(...(await notFoundProblems(out.page, 'signed out', open, checked)))
      await out.ctx.close()
      expect(found).toEqual([])
      expect([...problems, ...out.problems]).toEqual([])
      // The contrast check found controls to measure: fields, buttons, and
      // checkboxes and radios the browser draws (fewer on a phone, without
      // the sidebar).
      console.log(`contrast, ${size.width} px, ${theme}: ${tally.measured} controls measured, ${tally.sampled} sampled from their pixels`)
      expect(tally.measured, 'controls whose boundary was measured').toBeGreaterThan(size.desktop ? 1000 : 500)
      expect(tally.sampled, 'checkboxes and radios sampled from their pixels').toBeGreaterThan(20)
      // The inbox's ✔ and Help → Message features' table, at least.
      expect(tally.emoji, 'tag emoji measured from their pixels').toBeGreaterThan(10)
    })
  }
}

for (const theme of THEMES) {
  test(`the sidebar with 0, 1 and 30 topics, scrolled, ${theme}`, async ({ browser }) => {
    const found: string[] = []
    const all: string[] = []
    for (const [name, n] of Object.entries(MEMBERS)) {
      for (const size of WIDTHS) {
        const { ctx, page, problems } = await themed(browser, theme, size, { username: name, password: memberPassword(name) })
        await open(page, '/inbox')
        await expect(page.locator('.nav-topic')).toHaveCount(n)
        if (!size.desktop) await expect(page.getByRole('navigation', { name: 'Main' })).toBeHidden()
        found.push(...(await check(page, `${name}, ${size.width} px`, size.desktop)))
        if (size.desktop && n === 30) {
          // The list is longer than the window: the sidebar scrolls, and keeps its rhythm.
          const scrolled = await page.locator('nav.sidebar').evaluate((nav) => {
            nav.scrollTop = nav.scrollHeight
            return nav.scrollTop > 0
          })
          expect(scrolled, 'the sidebar scrolls with 30 topics').toBe(true)
          await page.getByRole('link', { name: /^layout-30-/ }).click()
          await expect(page.getByRole('link', { name: /^layout-30-/ })).toHaveAttribute('aria-current', 'page')
          found.push(...(await check(page, `${name}, ${size.width} px, scrolled, a topic open`, size.desktop)))
        }
        if (size.width === 1440) await page.screenshot({ path: `${SHOTS}/t1a-ui-sidebar-${n}-topics-1440-${theme}.png` })
        all.push(...problems)
        await ctx.close()
      }
    }
    expect(found).toEqual([])
    expect(all).toEqual([])
  })
}

/** The four screens of docs/specs/T1a-ui.md, as screenshots, and axe on the new pages. */
for (const theme of THEMES) {
  test(`the four screens, screenshots and axe, ${theme}`, async ({ browser }) => {
    const pages: [string, string][] = [
      ['admin-settings', '/admin/settings'],
      ['admin-settings-rate-limits', '/admin/settings/rate-limits'],
      ['admin-settings-attachments', '/admin/settings/attachments'],
      ['admin-templates', '/admin/templates'],
      ['admin-template-builtin', '/admin/templates/github'],
      ['admin-template-new', '/admin/templates/new?from=alertmanager'],
      ['connect', '/connect'],
      ['settings', '/settings'],
      ['settings-quiet-hours', '/settings/quiet-hours'],
    ]
    for (const size of [WIDTHS[1], WIDTHS[3]]) {
      const { ctx, page, problems } = await themed(browser, theme, size, ADMIN)
      for (const [name, path] of pages) {
        await open(page, path)
        await page.screenshot({ path: `${SHOTS}/t1a-ui-${name}-${size.width}-${theme}.png`, fullPage: true })
        if (size.desktop) await axe(page, `t1a-ui ${name} (${theme})`)
      }
      if (!size.desktop) await axe(page, `t1a-ui settings-quiet-hours, phone (${theme})`)
      await ctx.close()
      expect(problems).toEqual([])
    }
  })
}

// RC7: a repeats group's row, the group opened and one of its messages
// opened, a search result of a group, the grouping settings and the
// Overview's figure, at 1440 and at a phone's width, both themes, under
// every check above. The server under test answers in the shapes the app's
// own tests use (src/api/fixtures/groups.json), its times moved to today,
// so the pages are measured whatever that server groups.
const GROUPS = JSON.parse(readFileSync(new URL('../src/api/fixtures/groups.json', import.meta.url), 'utf8')) as {
  group: { last: number }
  list: { messages: Record<string, unknown>[] }
  groupPage: { messages: Record<string, unknown>[] }
  search: { messages: Record<string, unknown>[] }
}

/** The fixture's pages with every time moved by `by` seconds. */
function movedGroups(by: number): typeof GROUPS {
  const move = (m: Record<string, unknown>) => {
    const g = m.group as { first: number; last: number } | undefined
    return { ...m, time: (m.time as number) + by, ...(g ? { group: { ...g, first: g.first + by, last: g.last + by } } : {}) }
  }
  const page = (p: { messages: Record<string, unknown>[] }) => ({ ...p, messages: p.messages.map(move) })
  return { ...GROUPS, list: page(GROUPS.list), groupPage: page(GROUPS.groupPage), search: page(GROUPS.search) }
}

/** Answers in the round's shapes: the lists, a group, one message, deliveries, and grouping added to what the server says of a topic, the settings and Overview. */
async function answerGroups(page: Page) {
  const g = movedGroups(Math.floor(Date.now() / 1000) - 600 - GROUPS.group.last)
  const json = (body: unknown, status = 200) => ({ status, contentType: 'application/json', body: JSON.stringify(body) })
  await page.route(/\/api\/v1\/messages\?/, (r) => r.fulfill(json(new URL(r.request().url()).searchParams.has('q') ? { ...g.search, next: '' } : g.list)))
  await page.route(/\/api\/v1\/messages\/[^/?]+\/group\?/, (r) => r.fulfill(json(g.groupPage)))
  await page.route(/\/api\/v1\/messages\/[^/?]+\/group\/(read|unread)$/, (r) => r.fulfill({ status: 204 }))
  await page.route(/\/api\/v1\/messages\/[^/?]+\/deliveries$/, (r) => r.fulfill(json([])))
  await page.route(/\/api\/v1\/messages\/fim[^/?]+$/, (r) => {
    const id = new URL(r.request().url()).pathname.split('/').pop()
    const m = [...g.list.messages, ...g.groupPage.messages, ...g.search.messages].find((x) => x.id === id)
    return r.fulfill(json({ ...m, can_delete: true }))
  })
  const add = (path: RegExp, more: (body: Record<string, unknown>) => Record<string, unknown>) =>
    page.route(path, async (r) => {
      if (r.request().method() !== 'GET') return r.fallback()
      const res = await r.fetch()
      return r.fulfill({ response: res, json: more((await res.json()) as Record<string, unknown>) })
    })
  await add(/\/api\/v1\/topics\/alerts-uptime$/, (t) => ({ ...t, grouping: { repeats: true, quiet_minutes: 15 }, grouping_24h: { repeats: 374, saved: 1496 } }))
  await add(/\/api\/v1\/admin\/settings$/, (s) => ({ ...s, defaults: { ...(s.defaults as object), grouping: { repeats: true, quiet_minutes: 15 } } }))
  await add(/\/api\/v1\/admin\/overview$/, (o) => ({ ...o, grouping_24h: { repeats: 374, saved: 1496 } }))
}

for (const theme of THEMES) {
  test(`repeats groups, the row, opened, searched and set, ${theme}`, async ({ browser }) => {
    test.setTimeout(90_000)
    const found: string[] = []
    const all: string[] = []
    for (const size of [WIDTHS[1], WIDTHS[3]]) {
      const { ctx, page, problems } = await themed(browser, theme, size, ADMIN)
      await answerGroups(page)
      const checked = async (where: string) => found.push(...(await check(page, `${where}, ${size.width} px`, size.desktop)))
      await open(page, '/inbox')
      const row = page.locator('article.row.is-group')
      await expect(row.locator('.row-count')).toHaveText('×375')
      await expect(row.locator('.row-group')).toHaveText(/^First seen \d\d:\d\d · last seen \d\d:\d\d$/)
      await checked('/inbox, a group of 375')
      // The counter and the subject on one line at both widths: a glance reads them together.
      const [count, title] = await Promise.all([row.locator('.row-count').boundingBox(), row.locator('.row-title').boundingBox()])
      expect(count!.y - title!.y, 'the counter starts the title line').toBeLessThan(8)
      await row.locator('.row-hit').click()
      await expect(row.locator('.group-item')).toHaveCount(2)
      await checked('/inbox, the group opened')
      await row.locator('.group-item-hit').first().click()
      await expect(row.locator('.group-item.is-open .row-details')).toBeVisible()
      await checked('/inbox, one of the group opened')
      // A phone's finger: every button of the group at least 44 px high.
      if (!size.desktop) for (const b of await row.locator('.group-list button').all()) expect((await b.boundingBox())!.height, await b.innerText()).toBeGreaterThanOrEqual(44)
      if (size.desktop) await axe(page, `rc7 a group opened (${theme})`)
      if (size.width === 1440 || !size.desktop) await page.screenshot({ path: `${SHOTS}/rc7-group-${size.width}-${theme}.png`, fullPage: true })
      await open(page, '/search?q=passwd')
      await expect(page.locator('article.row .row-group').first()).toHaveText('One of 375 in its group')
      await checked('/search, results of a group')
      for (const path of ['/topics/alerts-uptime?tab=settings', '/admin/settings/topics-and-people']) {
        await open(page, path)
        await expect(page.getByLabel('Group repeats')).toBeChecked()
        await expect(page.getByLabel('Quiet time')).toHaveValue('15')
        await checked(path)
        found.push(...(await saveProblems(page, path)))
        await page.getByLabel('Group repeats').uncheck()
        await expect(page.getByLabel('Quiet time')).toBeDisabled()
        await expect(page.getByRole('button', { name: 'Save' })).toBeEnabled()
        await checked(`${path}, grouping turned off`)
        if (size.desktop) await axe(page, `rc7 ${path} (${theme})`)
        // As it was: nothing to ask about on leaving.
        await page.getByLabel('Group repeats').check()
        await expect(page.getByRole('button', { name: 'Save' })).toBeDisabled()
      }
      await open(page, '/topics/alerts-uptime')
      await expect(page.getByRole('list', { name: 'About this topic' })).toContainText('374 repeats grouped in the last 24 hours, 1496 fewer alerts')
      await checked('/topics/alerts-uptime, what grouping saved')
      await open(page, '/admin/overview')
      await expect(page.locator('.diag-card', { hasText: 'Grouping' })).toContainText('1496 fewer alerts in the last 24 hours')
      await checked('/admin/overview, what grouping saved')
      all.push(...problems)
      await ctx.close()
    }
    expect(found).toEqual([])
    expect(all).toEqual([])
  })
}

test('leaving a settings page with unsaved changes asks first', async ({ browser }) => {
  const { ctx, page, problems } = await themed(browser, 'dark', WIDTHS[1], ADMIN)
  await open(page, '/admin/settings/scheduled')
  await page.getByLabel('Longest delay').fill('48')
  await page.getByRole('link', { name: 'Back to Settings' }).click()
  const ask = page.getByRole('alertdialog', { name: 'Leave without saving?' })
  await expect(ask).toBeVisible()
  await axe(page, 't1a-ui leave without saving (dark)')
  await ask.getByRole('button', { name: 'Stay and save' }).click()
  await expect(page).toHaveURL(/\/admin\/settings\/scheduled$/)
  await expect(page.getByLabel('Longest delay')).toHaveValue('48')
  await page.getByRole('link', { name: 'Back to Settings' }).click()
  await page.getByRole('alertdialog').getByRole('button', { name: 'Leave without saving' }).click()
  await expect(page).toHaveURL(/\/admin\/settings$/)
  await expect(page.getByRole('link', { name: /^Scheduled delivery/ })).toContainText('3 days')
  // Saved, nothing asks.
  await page.getByRole('link', { name: /^Scheduled delivery/ }).click()
  await page.getByLabel('Longest delay').fill('48')
  await page.getByRole('button', { name: 'Save' }).click()
  await expect(page.getByText('Saved. In force now.')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Save' }), 'Save, once saved').toBeDisabled()
  await page.getByRole('link', { name: 'Back to Settings' }).click()
  await expect(page.getByRole('link', { name: /^Scheduled delivery/ })).toContainText('2 days')
  await ctx.close()
  expect(problems).toEqual([])
})

// The RC1 last pass, item 9: every destructive confirmation has a way back
// that changes nothing, found by pressing everything on every route, with
// every change held (e2e/confirmChecks.ts); what it found is written down.
test('every destructive confirmation has a way back that changes nothing', async ({ browser }) => {
  test.setTimeout(1_200_000)
  const { ctx, page, problems } = await themed(browser, 'dark', WIDTHS[1], ADMIN)
  await ctx.grantPermissions(['clipboard-read', 'clipboard-write'], { origin: ORIGIN })
  const walked = await walkConfirmations(ctx, page, ORIGIN, routes(), open)
  await ctx.close()
  writeFileSync('e2e-results/confirmations.json', JSON.stringify(walked, null, 1))
  console.log(`confirmations: ${walked.presses} presses; found:\n  ${walked.confirmations.join('\n  ')}`)
  expect(walked.problems).toEqual([])
  // It found what it is for: a template's, a token's, a person's and a message's, at least.
  expect(walked.confirmations.length).toBeGreaterThanOrEqual(5)
  expect(problems).toEqual([])
})

// RC1, the owner's review of PR 31, item 4: this Skirl runs with
// --no-rate-limit (firstload.ts), so its rate-limit page is fixed. It shows
// the limits as text, with nothing to type in and no Save, says they were
// turned off at start and where, and its times read as people write them.
test('the rate-limit page under --no-rate-limit is read-only and says where it was set', async ({ browser }) => {
  const { ctx, page, problems } = await themed(browser, 'light', WIDTHS[1], ADMIN)
  await open(page, '/admin/settings')
  await expect(page.getByRole('link', { name: /^Rate limits/ })).toContainText('Off (--no-rate-limit)')
  await page.getByRole('link', { name: /^Rate limits/ }).click()
  await expect(page.getByRole('heading', { level: 1, name: 'Rate limits' })).toBeVisible()
  const main = page.locator('.settings-body')
  await expect(main.getByRole('note')).toContainText('Rate limits are off. They were turned off when Skirl was started')
  await expect(main.getByRole('note')).toContainText('Set on the command line (--no-rate-limit); change it there and restart Skirl.')
  for (const role of ['textbox', 'spinbutton', 'checkbox', 'combobox', 'button'] as const) await expect(main.getByRole(role)).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Save' })).toHaveCount(0)
  await expect(main.getByRole('heading', { name: /^Sign-in attempts · in force$/ })).toBeVisible()
  await expect(main.getByRole('heading', { name: /^Signed out · off now$/ })).toBeVisible()
  for (const v of ['5 seconds', '500 ms', '1 minute', '10 minutes']) await expect(main.getByText(v, { exact: true })).toBeVisible()
  expect(await page.evaluate(goStyleTimes, GO_STYLE_TIME.source)).toEqual([])
  // Nothing to lose: leaving does not ask.
  await page.getByRole('link', { name: 'Back to Settings' }).click()
  await expect(page).toHaveURL(/\/admin\/settings$/)
  await ctx.close()
  expect(problems).toEqual([])
})

test('the help beside a template folds away and stays folded', async ({ browser }) => {
  const { ctx, page, problems } = await themed(browser, 'light', WIDTHS[1], ADMIN)
  await open(page, '/admin/templates/github')
  const help = page.locator('details.tpl-help')
  await expect(help).toHaveAttribute('open', '')
  await help.locator('summary').click()
  await expect(help).not.toHaveAttribute('open', '')
  await open(page, '/admin/templates/new')
  await expect(page.locator('details.tpl-help')).not.toHaveAttribute('open', '')
  await page.locator('details.tpl-help summary').click()
  await expect(page.locator('details.tpl-help')).toHaveAttribute('open', '')
  await ctx.close()
  expect(problems).toEqual([])
})

/**
 * Moves the page's held clock (Playwright's clock, paused) step ms at a
 * time, running what is due, until want shows, or 15 s of real time. With
 * step 0 the clock stands still: what is due now runs, and a preview that
 * waits for typing to pause never comes.
 */
async function heldUntil(page: Page, want: Locator, step = 0): Promise<boolean> {
  for (const end = Date.now() + 15_000; Date.now() < end; ) {
    await page.clock.runFor(step)
    if (await want.isVisible()) return true
    await new Promise((r) => setTimeout(r, 50))
  }
  return false
}

// The RC1 review, item 3: every template preview shows its result when its
// page opens, before anything is changed: a built-in, this server's own, a
// new one from a built-in, an empty new one, and the Send tab's "As it will
// arrive" under Any webhook. The page's clock is held from the moment the
// preview is on the page, so nothing that waits for a pause in typing can
// run. (The Send tab and the builder are loaded on demand, and React shows
// what it loaded after 300 ms; the clock moves 50 ms at a time until then.)
test('every template preview shows its result when its page opens', async ({ browser }) => {
  const cases: [string, RegExp][] = [
    ['/admin/templates/github', /ann pushed 2 commits to main/],
    ['/admin/templates/deploys', /firing/],
    ['/admin/templates/new?from=alertmanager', /DiskAlmostFull · nas01:9100/],
    ['/admin/templates/new', /triggered/],
    ['/topics/alerts-uptime?tab=send', /Mail server/],
  ]
  const all: string[] = []
  for (const [path, want] of cases) {
    const { ctx, page, problems } = await themed(browser, 'light', WIDTHS[1], ADMIN)
    await page.clock.install()
    await page.clock.pauseAt(new Date(Date.now() + 1_000))
    await page.goto(path)
    let preview = page.locator('.tpl-side-part', { has: page.getByRole('heading', { name: 'Preview', exact: true }) })
    if (path.includes('tab=send')) {
      const any = page.getByRole('button', { name: 'Any webhook', exact: true })
      expect(await heldUntil(page, any, 50), `${path}: Any webhook`).toBe(true)
      await any.click()
      preview = page.getByRole('region', { name: 'As it will arrive' })
      expect(await heldUntil(page, preview, 50), `${path}: As it will arrive`).toBe(true)
    }
    const card = preview.locator('.tpl-card', { hasText: want })
    expect.soft(await heldUntil(page, card), `${path}: the preview's result, with the clock held`).toBe(true)
    await expect(preview).not.toContainText('Change the template or the sample')
    await page.clock.resume()
    await ctx.close()
    all.push(...problems)
  }
  expect(all).toEqual([])
})


// RC1, the owner's last pass, item 1: Connect filled in "backups", which
// exists, as A new topic, and Continue asked to make it: the suggestion was
// worked out before the list of topics had arrived, and never again. Here
// the list is held until the page has drawn without it; then a name typed
// that is a topic, in another case, and topics made elsewhere while the
// page is open, under the suggestion and under a name typed.
test('Connect never calls an existing topic new: the list late, a name typed, topics made meanwhile', async ({ browser }) => {
  const { ctx, page, problems } = await themed(browser, 'light', WIDTHS[1], ADMIN)
  let release = () => {}
  const held = new Promise<void>((r) => {
    release = r
  })
  await page.route(/\/api\/v1\/topics$/, async (route) => {
    if (route.request().method() === 'GET') await held
    await route.continue()
  })
  await page.goto('/connect?sender=curl')
  await expect(page.getByRole('heading', { name: 'Where should curl send?' })).toBeVisible()
  const step = page.getByRole('region', { name: 'Where should curl send?' })
  // Soft, so that the old page's suggestion after the list is seen too.
  await expect.soft(page.getByLabel('Topic name'), 'no name is offered before the list is in').toHaveCount(0)
  await expect.soft(page.getByRole('button', { name: 'Continue' })).toHaveCount(0)
  await expect.soft(step.getByText('Loading…', { exact: true })).toBeVisible()
  release()
  const name = page.getByLabel('Topic name')
  await expect(name, 'backups exists: the suggestion moves on once the list is in').toHaveValue('backups-2')
  const note = step.locator('.form-error')
  await expect(note).toHaveCount(0)
  // Typed, in another case: a topic already, and Continue makes nothing.
  await name.fill('Backups')
  await expect(note).toHaveText('backups is a topic already, not a new one: use it as a topic you have, or type another name.')
  await expect(page.getByRole('button', { name: 'Continue' })).toBeDisabled()
  await name.press('Enter')
  await expect(page).toHaveURL(/\/connect\?sender=curl$/)
  await note.getByRole('button', { name: 'use it' }).click()
  await expect(page.getByLabel('Topic', { exact: true })).toHaveValue('backups')
  await page.getByRole('radio', { name: 'A new topic' }).check()
  await expect(name).toHaveValue('Backups')
  await expect(note).toContainText('backups is a topic already')
  // The suggestion follows the list until something is typed: backups-2
  // made elsewhere moves it on.
  const stream = page.waitForResponse((r) => r.url().endsWith('/api/v1/events'))
  await page.reload()
  await stream
  await expect(name).toHaveValue('backups-2')
  expect((await page.request.post('/api/v1/topics', { data: { name: 'backups-2' } })).status()).toBe(201)
  await expect(name).toHaveValue('backups-3')
  await expect(note).toHaveCount(0)
  // A name typed that a topic made meanwhile takes is no longer new.
  await name.fill('nightly-run')
  await expect(page.getByRole('button', { name: 'Continue' })).toBeEnabled()
  expect((await page.request.post('/api/v1/topics', { data: { name: 'nightly-run' } })).status()).toBe(201)
  await expect(note).toContainText('nightly-run is a topic already, not a new one')
  await expect(page.getByRole('button', { name: 'Continue' })).toBeDisabled()
  // A free name is new, and Continue makes it.
  await name.fill('connect-late')
  await expect(note).toHaveCount(0)
  await page.getByRole('button', { name: 'Continue' }).click()
  await expect(page.getByRole('heading', { name: /Set up curl to send to connect-late/ })).toBeVisible()
  await ctx.close()
  expect(problems).toEqual([])
})

// The polish round before 1.0.0: on a phone a subscribed topic's header was
// drawn without its Notifications button, whose code comes on demand, and
// everything under it moved down when it came. Its chunk is held until the
// page has drawn (e2e/heldChunk.ts).
for (const theme of THEMES) {
  test(`a topic's page on a phone does not move when its Notifications button arrives, ${theme}`, async ({ browser }) => {
    const { ctx, page, problems } = await themed(browser, theme, WIDTHS[3], ADMIN, { serviceWorkers: 'block' })
    const topic = (await (await page.request.get('/api/v1/topics/alerts-uptime')).json()) as { subscribed: boolean }
    expect(topic.subscribed, 'the admin subscribes to alerts-uptime, so a phone shows the button').toBe(true)
    const first = page.locator('.topic-messages article[data-message]').first()
    const moved = await movedWhenLoaded(page, '/topics/alerts-uptime', /\/assets\/TopicNotificationsSheet-[^/]*\.js$/, first, page.getByRole('button', { name: /^Notifications/ }), {
      header: page.locator('header.topic-header'),
      title: page.locator('h1'),
      tabs: page.getByRole('tablist'),
      'the first message': first,
    })
    await ctx.close()
    expect(moved).toEqual([])
    expect(problems).toEqual([])
  })
}

// docs/specs/RC6.md, section 2, item 3: while the person's request
// allowance is used up a page says so in one quiet line at its top, which
// fits beside everything else in both themes, on a desktop and a phone.
// One request is answered as the server answers once the allowance is
// used up; the line shows while the page waits, then while it updates more
// slowly for a minute.
for (const theme of THEMES) {
  test(`the line a page shows while the server is limiting requests, ${theme}`, async ({ browser }) => {
    test.setTimeout(60_000)
    const found: string[] = []
    for (const size of [WIDTHS[0], WIDTHS[3]]) {
      for (const path of ['/topics/alerts-uptime', '/admin/diagnostics']) {
        const { ctx, page, problems } = await themed(browser, theme, size, ADMIN)
        let refused = false
        await page.route('**/api/v1/devices', (route) => {
          if (refused || route.request().method() !== 'GET') return route.fallback()
          refused = true
          return route.fulfill({ status: 429, headers: { 'Retry-After': '3', 'Content-Type': 'application/json' }, body: '{"code":42901,"http":429,"error":"limit reached: too many requests"}' })
        })
        await page.goto(path)
        const line = page.locator('.limit-notice')
        await expect(line).toContainText('The server is limiting requests for a moment. This page loads by itself in 3 seconds.')
        found.push(...(await check(page, `${path}, ${size.width} px, waiting for the allowance`, size.desktop)))
        await expect(line).toContainText('so for a minute this page updates every 15 seconds', { timeout: 10_000 })
        await expect(page.locator('h1').first()).toBeVisible()
        await expect(page.getByText(/^Loading…$/)).toHaveCount(0)
        found.push(...(await check(page, `${path}, ${size.width} px, updating more slowly`, size.desktop)))
        await ctx.close()
        expect(problems).toEqual([])
      }
    }
    expect(found).toEqual([])
  })
}
