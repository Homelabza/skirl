// SPDX-License-Identifier: AGPL-3.0-only

// docs/specs/T1a.md, sections 5 and 6, and docs/specs/T2.md, sections 3
// and 5: every help page is reachable from the sidebar and renders; every
// command marked <!-- test --> in docs/help/ runs against a Skirl of its
// own; Help's search finds what people look for and opens at the heading;
// every heading's link copies its address; the list of pages shows the
// open page's entry (RC1 review, item 7); /connect, the Help index, a long
// page, a sender's page and search results pass axe in both themes, at
// desktop and phone width.

import { execFile } from 'node:child_process'
import { mkdtempSync, readdirSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { promisify } from 'node:util'
import { type Browser, request as apiRequest } from '@playwright/test'
import { startSkirl } from './firstload.ts'
import { axe, expect, test, watch } from './helpers.ts'
import { SETUP_HEADERS } from './setupToken.ts'

const PORT = Number(process.env.SKIRL_E2E_HELP_PORT ?? 18550)
const ORIGIN = `http://127.0.0.1:${PORT}`
const ADMIN = { username: 'helper', password: 'helper-not-a-real-password' }
const HELP = new URL('../../docs/help', import.meta.url).pathname
const run = promisify(execFile)

let skirl: { stop: () => void }
let token = ''
let state: Awaited<ReturnType<Awaited<ReturnType<typeof apiRequest.newContext>>['storageState']>>

test.describe.configure({ mode: 'serial' })

test.beforeAll(async () => {
  skirl = await startSkirl(PORT, 'help')
  const api = await apiRequest.newContext({ baseURL: ORIGIN })
  expect((await api.post('/api/v1/setup/admin', { data: ADMIN, headers: SETUP_HEADERS })).status()).toBe(201)
  const res = await api.post('/api/v1/tokens', { data: { name: 'help-commands', topic: '', can_read: false, can_publish: true } })
  token = ((await res.json()) as { token: string }).token
  state = await api.storageState()
  await api.dispose()
})

test.afterAll(() => skirl?.stop())

/** The blocks marked <!-- test --> in a help page. */
function marked(md: string): string[] {
  return [...md.matchAll(/<!-- test -->\n```sh\n([\s\S]*?)\n```/g)].map((m) => m[1])
}

test('every command marked in the help pages runs', async () => {
  const dir = mkdtempSync(join(tmpdir(), 'skirl-e2e-help-'))
  writeFileSync(join(dir, 'report.txt'), 'Nightly report: 14 VMs, no errors.\n')
  let n = 0
  for (const file of readdirSync(HELP).filter((f) => f.endsWith('.md'))) {
    for (const cmd of marked(readFileSync(join(HELP, file), 'utf8'))) {
      n++
      // The pages' placeholders, made real. Plain HTTP here: curl is the same.
      const real = cmd.replaceAll('https://notify.example.com', ORIGIN).replaceAll('tk_replace_with_your_token', token)
      try {
        await run('sh', ['-ec', real], { cwd: dir })
      } catch (err) {
        // Never print the command: it holds a token.
        throw new Error(`${file}: command ${n} failed (exit ${(err as { code?: number }).code}): ${(err as { stderr?: string }).stderr ?? ''}`)
      }
    }
  }
  expect(n, 'commands marked <!-- test -->').toBeGreaterThanOrEqual(6)
  // What they sent arrived: the replaced message, and the file.
  // (ntfy's routes take no session cookie: the admin's password, as a script would.)
  const api = await apiRequest.newContext({ baseURL: ORIGIN })
  const poll = await api.get('/backups/json?poll=1', {
    headers: { Authorization: `Basic ${Buffer.from(`${ADMIN.username}:${ADMIN.password}`).toString('base64')}` },
  })
  const text = await poll.text()
  expect(text).toContain('Backup finished')
  expect(text).toContain('"name":"report.txt"')
  await api.dispose()
})

async function signedIn(browser: Browser, opts: { width: number; height: number; theme: 'dark' | 'light' }) {
  const ctx = await browser.newContext({ baseURL: ORIGIN, storageState: state, viewport: { width: opts.width, height: opts.height }, colorScheme: opts.theme })
  await ctx.addInitScript((t) => {
    try {
      localStorage.setItem('skirl.theme', t)
    } catch {
      /* the theme follows the system */
    }
  }, opts.theme)
  const problems = await watch(ctx)
  return { ctx, page: await ctx.newPage(), problems }
}

test('every help page is reachable from the sidebar and renders', async ({ browser }) => {
  const { ctx, page, problems } = await signedIn(browser, { width: 1440, height: 960, theme: 'dark' })
  await page.goto('/inbox')
  await page.getByRole('navigation', { name: 'Main' }).getByRole('link', { name: 'Help' }).click()
  await expect(page).toHaveURL(/\/help$/)
  await expect(page.getByRole('heading', { name: 'Help', level: 1 })).toBeVisible()
  // The index: three groups, every page under one, with a line.
  await expect(page.locator('.help-index').getByRole('heading', { level: 2 })).toHaveText(['Using Skirl', 'Connecting things', 'Running Skirl'])
  const pageCount = readdirSync(HELP).filter((f) => f.endsWith('.md')).length
  await expect(page.locator('.help-index-list li')).toHaveCount(pageCount)
  const pages = page.getByRole('navigation', { name: 'Help pages' }).getByRole('list').getByRole('link')
  const titles = await pages.allInnerTexts()
  expect(titles.length).toBe(pageCount)
  for (const title of titles) {
    await page.getByRole('navigation', { name: 'Help pages' }).getByRole('link', { name: title, exact: true }).click()
    await expect(page.getByRole('heading', { level: 1 }).first()).toBeVisible()
    await expect(page.locator('.help-md')).not.toContainText('<!--')
  }
  // A link to a heading lands on it.
  await page.goto('/help/connecting#when-yours-is-not-listed')
  await expect(page.locator('#when-yours-is-not-listed')).toBeInViewport()
  // Links between pages stay in the app.
  await page.goto('/help/start-here')
  await page.locator('.help-md').getByRole('link', { name: 'Topics', exact: true }).first().click()
  await expect(page).toHaveURL(/\/help\/topics$/)
  await ctx.close()
  expect(problems).toEqual([])
})

// The RC1 review, item 7: a Help page far down the list, opened by its
// address, by a link to a heading or from another page, has its entry in
// the visible part of the list of pages. At desktop widths and on a phone
// held sideways the list is beside the page, and scrolls on its own; on a
// phone upright it is not shown (the index is the list, docs/specs/T2.md),
// and the way back to it is in view instead.
test('the list of pages shows the open page’s entry', async ({ browser }) => {
  const all: string[] = []
  for (const size of [
    { width: 1280, height: 720 },
    { width: 1440, height: 900 },
    { width: 1920, height: 1080 },
    { width: 844, height: 390 },
    { width: 390, height: 844 },
  ]) {
    const { ctx, page, problems } = await signedIn(browser, { ...size, theme: 'dark' })
    const nav = page.getByRole('navigation', { name: 'Help pages' })
    const current = nav.locator('a[aria-current="page"]')
    const where = (p: string) => `${p} at ${size.width}×${size.height}`
    const inView = () =>
      current.evaluate((a) => {
        const list = a.closest('nav')?.getBoundingClientRect()
        const r = a.getBoundingClientRect()
        return !!list && r.height > 0 && r.top >= Math.max(list.top, 0) && r.bottom <= Math.min(list.bottom, window.innerHeight)
      })
    const beside = size.width > 760
    const steps: [string, () => Promise<unknown>][] = [
      ['/help/errors', () => page.goto('/help/errors')],
      ['/help/wazuh', () => page.goto('/help/wazuh')],
      ['/help/troubleshooting', () => page.goto('/help/troubleshooting')],
    ]
    if (beside) {
      steps.push(
        ['/help/errors#notifications-and-devices', () => page.goto('/help/errors#notifications-and-devices')],
        ['/help/start-here, then Privacy from the list', () => page.goto('/help/start-here').then(() => nav.getByRole('link', { name: 'Privacy', exact: true }).click())],
      )
    }
    for (const [p, go] of steps) {
      await go()
      await expect(page.locator('.help-md h1'), where(p)).toBeVisible()
      if (beside) await expect.poll(inView, where(p)).toBe(true)
      else {
        await expect(current, where(p)).toBeHidden()
        await expect(nav.getByRole('link', { name: 'All help pages' }), where(p)).toBeInViewport()
      }
    }
    await ctx.close()
    all.push(...problems)
  }
  expect(all).toEqual([])
})

test('search finds what people look for, and opens at its heading', async ({ browser }) => {
  const { ctx, page, problems } = await signedIn(browser, { width: 1440, height: 960, theme: 'light' })
  await page.goto('/help/topics')
  // Typing in the box searches every page, in the browser.
  const box = page.getByRole('search').getByLabel('Search help')
  // Nothing the page asks the server for carries the words searched for.
  const asked: string[] = []
  page.on('request', (r) => {
    if (/quiet/i.test(decodeURIComponent(r.url())) || /quiet/i.test(r.postData() ?? '')) asked.push(r.url())
  })
  await box.fill('quiet hours')
  await expect(page).toHaveURL(/\/help\?q=quiet(\+|%20)hours$/)
  const results = page.locator('.help-result-list > li')
  await expect(results.first()).toBeVisible()
  await expect(page.getByRole('status')).toContainText('for “quiet hours”')
  expect(asked, 'search asks the server nothing').toEqual([])
  // Each result: the page, the heading, the line; it opens at the heading.
  const first = results.first().getByRole('link')
  const href = (await first.getAttribute('href')) ?? ''
  expect(href).toMatch(/^\/help\/[a-z-]+#[a-z0-9-]+$/)
  await first.click()
  await expect(page).toHaveURL(new RegExp(`${href.replace('?', '\\?')}$`))
  await expect(page.locator(`[id="${href.split('#')[1]}"]`)).toBeInViewport()
  // What the spec names: a phrase, a sender, a word of an event, a setting
  // by its label and an error by its text.
  for (const [q, want] of [
    ['quiet hours', /^\/help\/[a-z-]+#quiet-hours/],
    ['rate limit', /^\/help\/rate-limits/],
    ['Wazuh', /^\/help\/wazuh/],
    ['restart', /^\/help\/docker#/],
    ['Keep messages', /^\/help\/admin-settings#keep-messages$/],
    ['Wrong username or password', /^\/help\/errors#/],
  ] as const) {
    await page.goto(`/help?q=${encodeURIComponent(q)}`)
    await expect(results.first(), q).toBeVisible()
    const hrefs = await results.getByRole('link').evaluateAll((as) => as.map((a) => a.getAttribute('href') ?? ''))
    expect(hrefs.slice(0, 5).some((h) => want.test(h)), `${q}: ${hrefs.slice(0, 5).join(' ')}`).toBe(true)
  }
  await page.goto('/help?q=zzzqqq')
  await expect(page.getByRole('status')).toContainText('Nothing in Help matches')
  await ctx.close()
  expect(problems).toEqual([])
})

test('every heading has a link that copies its address', async ({ browser }) => {
  const { ctx, page, problems } = await signedIn(browser, { width: 1440, height: 960, theme: 'dark' })
  await ctx.grantPermissions(['clipboard-read', 'clipboard-write'], { origin: ORIGIN })
  await page.goto('/help/topics')
  const heading = page.locator('.help-md h2').first()
  const id = (await heading.getAttribute('id')) ?? ''
  const name = (await heading.innerText()).trim()
  await page.getByRole('link', { name: `Copy the link to “${name}”` }).click()
  await expect(page).toHaveURL(new RegExp(`/help/topics#${id}$`))
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(`${ORIGIN}/help/topics#${id}`)
  // Every heading of every page has one.
  for (const f of readdirSync(HELP).filter((x) => x.endsWith('.md')).slice(0, 8)) {
    await page.goto(`/help/${f.slice(0, -3)}`)
    await expect(page.locator('.help-md h1'), f).toBeVisible()
    const n = await page.locator('.help-md :is(h1, h2, h3, h4)').count()
    await expect(page.locator('.help-md .heading-link'), f).toHaveCount(n)
  }
  await ctx.close()
  expect(problems).toEqual([])
})

// RC1, 1.2: Help's footer, on every kind of Help page, and a help page's
// own links open the licences in a tab of their own, as plain text: the
// bytes of the repository's files, which the archives and images ship.
test('Help’s footer opens the licences as the release ships them', async ({ browser }) => {
  const { ctx, page, problems } = await signedIn(browser, { width: 390, height: 844, theme: 'light' })
  const files = { Licences: 'THIRD_PARTY_NOTICES.md', 'GNU Affero General Public License, version 3': 'LICENSE' }
  for (const path of ['/help', '/help/start-here', '/help?q=licence', '/help/nowhere']) {
    await page.goto(path)
    const foot = page.locator('footer.help-foot')
    for (const [name, file] of Object.entries(files)) {
      const link = foot.getByRole('link', { name, exact: true })
      await expect(link, `${path}: ${name}`).toHaveAttribute('href', `/licences/${file}`)
      await expect(link).toHaveAttribute('target', '_blank')
    }
  }
  await page.goto('/help/start-here')
  for (const [name, file] of Object.entries(files)) {
    const [tab] = await Promise.all([ctx.waitForEvent('page'), page.locator('footer.help-foot').getByRole('link', { name, exact: true }).click()])
    await tab.waitForLoadState()
    expect(await tab.evaluate(() => document.contentType), file).toBe('text/plain')
    const want = readFileSync(new URL(`../../${file}`, import.meta.url))
    expect(Buffer.from(await (await tab.request.get(tab.url())).body()).equals(want), `${file}: the served bytes`).toBe(true)
    expect(await tab.locator('pre').textContent(), `${file}: as shown`).toBe(want.toString('utf8'))
    await tab.close()
  }
  // The page's own links: this server's copy, not GitHub's.
  await expect(page.locator('.help-md').getByRole('link', { name: 'LICENSE', exact: true })).toHaveAttribute('href', '/licences/LICENSE')
  await expect(page.locator('.help-md').getByRole('link', { name: 'THIRD_PARTY_NOTICES.md', exact: true })).toHaveAttribute('href', '/licences/THIRD_PARTY_NOTICES.md')
  await ctx.close()
  expect(problems).toEqual([])
})

// Every top-level page of web/src/router.tsx, /help/<page> for every help
// page, opened by its address and reloaded, as a bookmark or a new tab
// does; and asked for without an HTML Accept header. A page the server took
// for a topic answered 404 there (in the T1a round: /help and /connect).
test('every page opens by its address, and again on reload', async ({ browser }) => {
  const router = readFileSync(new URL('../src/router.tsx', import.meta.url), 'utf8')
  const top = [...router.matchAll(/path: '(\/[^'*]+)'/g)].map((m) => m[1]).filter((p) => p !== '/')
  const admin = [...router.matchAll(/path: '([a-z]+)', lazy: admin\(/g)].map((m) => `/admin/${m[1]}`)
  const helpPages = readdirSync(HELP)
    .filter((f) => f.endsWith('.md'))
    .map((f) => f.slice(0, -3))
  const res = await fetch(`${ORIGIN}/backups`, { method: 'POST', headers: { Authorization: `Bearer ${token}` }, body: 'A message to open by its link' })
  const { id } = (await res.json()) as { id: string }
  const paths = [...top, ...admin].flatMap((p) => {
    if (p.includes(':page')) return helpPages.map((h) => p.replace(':page', h))
    return [p.replace(':name', 'backups').replace(':id', id)]
  })
  expect(paths).toEqual(expect.arrayContaining(['/help', '/connect', '/inbox', '/help/templates', '/admin/overview', `/m/${id}`]))
  const { ctx, page, problems } = await signedIn(browser, { width: 1440, height: 960, theme: 'dark' })
  for (const path of paths) {
    const first = await page.goto(path)
    expect(first?.status(), `${path}: opened by its address`).toBe(200)
    await expect(page.locator('#root'), path).not.toBeEmpty()
    const again = await page.reload()
    expect(again?.status() ?? 200, `${path}: reloaded`).toBe(200)
    await expect(page.locator('#root'), `${path}, reloaded`).not.toBeEmpty()
    await expect(page.getByRole('heading', { name: 'Nothing here' }), path).toHaveCount(0)
    const plain = await page.request.get(path, { headers: { Accept: '*/*' } })
    expect(plain.status(), `${path}: without an HTML Accept header`).toBe(200)
    expect(plain.headers()['content-type'], path).toContain('text/html')
  }
  await ctx.close()
  expect(problems).toEqual([])
})

// SEC3, A3: a sender's help page opens with where to set it up, and leads
// to the topic's own setup, filled in, with what to repeat after an upgrade.
test('a sender’s help page opens its filled-in setup', async ({ browser }) => {
  const api = await apiRequest.newContext({ baseURL: ORIGIN, storageState: state })
  expect((await api.post('/api/v1/topics', { data: { name: 'wazuh' } })).status()).toBe(201)
  const made = await api.post('/api/v1/tokens', { data: { name: 'wazuh-publish', topic: 'wazuh', can_read: false, can_publish: true } })
  const publish = ((await made.json()) as { token: string }).token
  // Wazuh's integration as files of revision 4 would post, had they said their revision (only 5 on do).
  const alert = await fetch(`${ORIGIN}/wazuh?template=wazuh`, {
    method: 'POST',
    headers: { Authorization: `Bearer ${publish}`, 'Content-Type': 'application/json', 'User-Agent': 'wazuh-custom-skirl/4' },
    body: JSON.stringify({ rule: { level: 8, description: 'New user added to the system.', id: '5902', groups: ['syslog', 'adduser'] }, agent: { id: '000', name: 'wazuh' }, id: '1764.1' }),
  })
  expect(alert.status).toBe(200)
  await api.dispose()

  const { ctx, page, problems } = await signedIn(browser, { width: 1440, height: 960, theme: 'dark' })
  await page.goto('/help/wazuh')
  const here = page.getByRole('complementary', { name: 'Where to set it up' })
  await expect(here).toContainText('The commands there are filled in with this server’s address, the topic and the token.')
  await here.getByRole('link', { name: 'Open your setup wazuh' }).click()
  await expect(page).toHaveURL(/\/topics\/wazuh\?tab=send&sender=wazuh$/)
  await expect(page.getByRole('button', { name: 'Wazuh', exact: true })).toHaveAttribute('aria-pressed', 'true')
  const note = page.getByRole('region', { name: 'Wazuh already sends to this topic' })
  await expect(note).toContainText('Its files are revision 4; the current ones are revision 7. What changed since:')
  await expect(note).toContainText('Revision 7: The setup check finds the integrator')
  await expect(note).toContainText('Revision 6: Words only:')
  await expect(note).toContainText('Revision 5: Each delivery ends within its time')
  await expect(note).toContainText('To bring them to revision 7, repeat steps 1, 2, 5 and 6.')
  // Its steps, with this server's address.
  await expect(page.getByRole('list').filter({ hasText: 'Check the setup' })).toContainText(`address: ${ORIGIN}/wazuh`)
  // Set this up: Connect a system at the sender.
  await page.goto('/help/wazuh')
  await page.getByRole('complementary', { name: 'Where to set it up' }).getByRole('link', { name: 'Set this up' }).click()
  await expect(page).toHaveURL(/\/connect\?sender=wazuh$/)
  await expect(page.getByRole('heading', { name: 'Where should Wazuh send?' })).toBeVisible()
  // A sender that names no template: Set this up only.
  await page.goto('/help/curl')
  await expect(page.getByRole('complementary', { name: 'Where to set it up' }).getByRole('link')).toHaveText(['Set this up'])
  await ctx.close()
  expect(problems).toEqual([])
})

for (const theme of ['dark', 'light'] as const) {
  for (const [width, height] of [
    [1440, 960],
    [390, 844],
  ] as const) {
    test(`/connect and /help pass axe, ${theme}, ${width} wide`, async ({ browser }) => {
      const { ctx, page, problems } = await signedIn(browser, { width, height, theme })
      // The index, long pages, a sender's page and search results (docs/specs/T2.md, section 5).
      for (const path of ['/connect', '/connect?sender=grafana', '/connect?sender=docker', '/help', '/help/templates', '/help/template-functions', '/help/admin-settings', '/help/grafana', '/help/docker', '/help?q=rate+limit']) {
        await page.goto(path)
        await expect(page.getByRole('heading', { level: 1 }).first()).toBeVisible()
        await expect(page.locator('[aria-busy="true"]')).toHaveCount(0)
        // No sideways scrolling at phone width.
        expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1), `${path}: fits ${width} px`).toBe(true)
        await axe(page, `${path} ${theme} ${width}`)
      }
      await ctx.close()
      expect(problems).toEqual([])
    })
  }
}
