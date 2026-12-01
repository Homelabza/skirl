// SPDX-License-Identifier: AGPL-3.0-only

// The M3 flows (docs/specs/M3.md, section 10), in order, against one fresh
// server: the first test creates the admin.
import { mkdirSync, writeFileSync } from 'node:fs'
import type { BrowserContext } from '@playwright/test'
import { ADMIN, BASE, createToken, curlPublish, curlPublishBasic, expect, row, signIn, test, watch } from './helpers.ts'
import { SETUP_TOKEN } from './setupToken.ts'

test.describe.configure({ mode: 'serial' })

let token = ''

test('1. a fresh server asks for an admin, then shows the empty inbox and sends from the composer', async ({ page }) => {
  await page.goto('/')
  await expect(page).toHaveURL(/\/setup$/)
  // Every route leads to setup while there is no admin.
  await page.goto('/topics/anything')
  await expect(page).toHaveURL(/\/setup$/)
  await expect(page.getByRole('heading', { name: 'Admin account', exact: true })).toBeVisible()
  await page.getByLabel('Username', { exact: true }).fill(ADMIN.username)
  await page.getByLabel('Display name', { exact: true }).fill('Ops Team')
  await page.getByLabel('Password', { exact: true }).fill(ADMIN.password)
  // The setup token (SEC2, AUTH4): the step says where the server printed it.
  await expect(page.getByRole('region', { name: 'Admin account' }).locator('pre.code', { hasText: 'grep setup_token' }).first()).toBeVisible()
  await page.getByLabel('Setup token', { exact: true }).fill(SETUP_TOKEN)
  await page.getByRole('button', { name: 'Create admin account' }).click()

  // The new admin lands on step 2 of the wizard (M5), and may finish later.
  await expect(page.getByRole('heading', { name: 'Public address', exact: true })).toBeVisible()
  await expect(page.getByRole('textbox', { name: 'Public address' })).toHaveValue(BASE)
  await page.getByRole('button', { name: 'Finish later' }).click()
  await expect(page).toHaveURL(/\/inbox$/)
  await expect(page.getByRole('region', { name: 'Setup' })).toContainText('Setup is not finished')
  await expect(page.getByRole('heading', { name: 'No topics yet' })).toBeVisible()
  await expect(page.locator('pre.code')).toHaveText(`curl -u ${ADMIN.username} -d "Hello from curl" ${BASE}/backups`)
  // The form suggests the same topic, which this admin may make.
  await expect(page.getByLabel('Topic', { exact: true })).toHaveAttribute('placeholder', 'backups')

  await page.getByLabel('Topic', { exact: true }).fill('backups')
  await page.getByLabel('Title', { exact: true }).fill('Nightly backup finished')
  await page.getByLabel('Text', { exact: true }).fill('pve-01 → offsite. 14 VMs, no errors.')
  await page.getByRole('button', { name: 'Send' }).click()

  const r = row(page, 'Nightly backup finished')
  await expect(r).toBeVisible()
  await expect(r).toHaveClass(/is-unread/)
  await expect(page.getByRole('navigation', { name: 'Main' }).getByRole('link', { name: /Inbox/ })).toContainText('1')
  // /setup is the wizard for admins now, at the first step not done.
  await page.goto('/setup')
  await expect(page.getByText('Setup · step 2 of 5')).toBeVisible()
})

test('2. a message published with curl and a token appears in the open inbox', async ({ page }) => {
  await signIn(page)
  token = await createToken(page.request, 'e2e')
  await expect(row(page, 'Nightly backup finished')).toBeVisible()
  const inbox = page.getByRole('navigation', { name: 'Main' }).getByRole('link', { name: /Inbox/ })
  await expect(inbox).toContainText('1')

  await curlPublish(token, 'alerts', 'SMTP port 25 not responding', { Title: 'Mail server down', Priority: '5' })
  const r = row(page, 'Mail server down')
  await expect(r).toBeVisible({ timeout: 2000 })
  await expect(r).toHaveClass(/is-unread/)
  await expect(r.locator('.prio')).toHaveText('5')
  await expect(inbox).toContainText('2')
  await expect(page.getByRole('navigation', { name: 'Main' }).getByRole('link', { name: /alerts/ })).toBeVisible()

  // The acceptance line: curl -u <admin> -d hello <address>/first, in the
  // inbox within a second, unread, and the count goes up.
  await curlPublishBasic(ADMIN, 'first', 'hello')
  const hello = row(page, 'hello')
  await expect(hello).toBeVisible({ timeout: 1000 })
  await expect(hello).toHaveClass(/is-unread/)
  await expect(inbox).toContainText('3', { timeout: 1000 })
})

/**
 * What a page's event stream and list fetches did, with times, for a
 * failure of test 3 that only CI has shown. Titles and paths only.
 */
async function streamLog(ctx: BrowserContext, name: string, into: string[]) {
  await ctx.addInitScript(() => {
    const t = () => (performance.timeOrigin + performance.now()) % 100_000
    const ES = window.EventSource
    window.EventSource = class extends ES {
      constructor(url: string | URL, init?: EventSourceInit) {
        super(url, init)
        console.debug(`[stream] ${t().toFixed(0)} open`)
        for (const ev of ['hello', 'message', 'topics', 'read']) {
          this.addEventListener(ev, (e) => {
            const d = (e as MessageEvent<string>).data ?? ''
            console.debug(`[stream] ${t().toFixed(0)} ${ev} ${ev === 'message' ? (JSON.parse(d) as { title?: string }).title : ''}`)
          })
        }
      }
    } as typeof EventSource
    const f = window.fetch
    window.fetch = async (...args: Parameters<typeof fetch>) => {
      const u = String(args[0])
      const list = /\/api\/v1\/(messages|topics)\b/.test(u)
      if (list) console.debug(`[stream] ${t().toFixed(0)} fetch ${u}`)
      const res = await f(...args)
      if (list && u.includes('/messages')) {
        void res
          .clone()
          .json()
          .then(
            (b: { messages?: { title?: string }[] }) =>
              console.debug(`[stream] ${t().toFixed(0)} got ${u}: ${(b.messages ?? []).slice(0, 3).map((m) => m.title).join(' | ')}`),
            () => {},
          )
      }
      return res
    }
  })
  ctx.on('console', (m) => {
    if (m.text().startsWith('[stream]')) into.push(`${name} ${m.text().slice(9)}`)
  })
}

test('3. two browsers signed in as the same user stay in sync on read state', async ({ browser }) => {
  const a = await browser.newContext()
  const b = await browser.newContext()
  const log: string[] = []
  await streamLog(a, 'A', log)
  await streamLog(b, 'B', log)
  const problems = [...(await watch(a)), ...(await watch(b))]
  const pa = await a.newPage()
  const pb = await b.newPage()
  await signIn(pa)
  await signIn(pb)
  for (const n of ['one', 'two', 'three']) {
    await curlPublish(token, 'sync', `body ${n}`, { Title: `Sync ${n}` })
    log.push(`- ${((Date.now() % 100_000)).toFixed(0)} published Sync ${n}`)
  }
  try {
    for (const p of [pa, pb]) await expect(row(p, 'Sync three')).toBeVisible()
  } finally {
    await test.info().attach('event stream log', { body: log.join('\n'), contentType: 'text/plain' })
    mkdirSync('e2e-results', { recursive: true })
    writeFileSync('e2e-results/flows-3-stream.log', log.join('\n'))
  }

  // Open a row in A (marks it read): B follows within 2 s.
  await row(pa, 'Sync two').getByRole('button', { name: /Sync two/ }).click()
  await expect(row(pa, 'Sync two')).toHaveClass(/is-read/)
  await expect(row(pb, 'Sync two')).toHaveClass(/is-read/, { timeout: 2000 })
  await expect(row(pb, 'Sync one')).toHaveClass(/is-unread/)

  // Mark unread from the row menu in A.
  await row(pa, 'Sync two').getByRole('button', { name: 'More actions' }).click()
  await pa.getByRole('menuitem', { name: 'Mark unread' }).click()
  await expect(row(pb, 'Sync two')).toHaveClass(/is-unread/, { timeout: 2000 })

  // Mark all read in B: A follows, and the count goes.
  await pb.getByRole('button', { name: 'Mark all read' }).click()
  for (const t of ['Sync one', 'Sync two', 'Sync three', 'Mail server down', 'hello']) {
    await expect(row(pa, t)).toHaveClass(/is-read/, { timeout: 2000 })
  }
  await expect(pa.getByRole('navigation', { name: 'Main' }).getByRole('link', { name: /Inbox/ })).toHaveText('Inbox', { timeout: 2000 })
  // A newer message is still unread after the mark-all.
  await curlPublish(token, 'sync', 'after', { Title: 'Sync four' })
  await expect(row(pa, 'Sync four')).toHaveClass(/is-unread/)
  await expect(row(pb, 'Sync four')).toHaveClass(/is-unread/)
  await a.close()
  await b.close()
  expect(problems).toEqual([])
})

test('4. search finds a message by a word in its text and by a tag', async ({ page }) => {
  await curlPublish(token, 'nas', 'SMART attribute 5 went from 8 to 24 since yesterday.', { Title: 'Disk 3: sectors rising', Tags: 'floppy_disk,warning,bay3', Priority: '4' })
  await signIn(page)
  // From the sidebar field: the query goes into the URL.
  await page.getByRole('search').getByLabel('Search', { exact: true }).fill('attribute')
  await expect(page).toHaveURL(/\/search\?q=attribute/)
  const r = row(page, 'Disk 3: sectors rising')
  await expect(r).toBeVisible()
  await expect(r.locator('mark')).toHaveText(['attribute'])
  await expect(page.locator('article.row')).toHaveCount(1)
  // Tags that are emoji short codes show as emoji before the title
  // (docs/specs/M6b.md, section 6); the others as labels.
  await expect(r.locator('.row-emoji')).toHaveText('💾 ⚠️')
  await expect(r.locator('.tag')).toHaveText(['bay3'])
  // By tag, through the URL directly: a label, and one shown as an emoji.
  await page.goto('/search?q=bay3')
  await expect(row(page, 'Disk 3: sectors rising').locator('.tag mark')).toHaveText(['bay3'])
  await page.goto('/search?q=floppy_disk')
  await expect(row(page, 'Disk 3: sectors rising')).toBeVisible()
  // A prefix of the last word, any case.
  await page.goto('/search?q=SECT')
  await expect(row(page, 'Disk 3: sectors rising')).toBeVisible()
  // Nothing matches: an empty list, no error.
  await page.goto(`/search?q=${encodeURIComponent('"* OR NOT (')}`)
  await expect(page.getByText('No messages match.')).toBeVisible()
})

test('5. markup and a javascript: click URL in a message render as inert text', async ({ page }) => {
  const evil = '<img src=x onerror=alert(1)>'
  await curlPublish(token, 'alerts', `${evil} and <script>alert(2)</script> javascript:alert(3)`, {
    Title: evil,
    Click: 'javascript:alert(4)',
    Actions: 'view, Run it, javascript:alert(5); view, Docs, https://docs.ntfy.sh/',
  })
  await signIn(page)
  const r = row(page, evil)
  await expect(r).toBeVisible()
  await expect(r.getByRole('heading')).toHaveText(evil)
  await expect(r.locator('.row-text')).toHaveText(`${evil} and <script>alert(2)</script> javascript:alert(3)`)
  await r.getByRole('button', { name: evil }).click()
  await expect(r.getByRole('button', { name: 'Run it' })).toBeDisabled()
  await expect(r.getByRole('link', { name: 'Docs' })).toHaveAttribute('rel', 'noopener noreferrer')
  await expect(page.locator('article img, article script')).toHaveCount(0)
  await expect(page.locator('[href^="javascript" i]')).toHaveCount(0)
  // The heading is not a link (the click URL was refused).
  await expect(r.getByRole('heading').getByRole('link')).toHaveCount(0)
  // No dialog opened: the watch fixture fails the test if one does.
})

test('6. after signing out the old session cookie no longer works', async ({ page, playwright }) => {
  await signIn(page)
  const cookies = await page.context().cookies()
  const session = cookies.find((c) => c.name === 'skirl_session' || c.name === '__Host-skirl_session')
  expect(session, 'session cookie').toBeTruthy()
  await page.getByRole('button', { name: /Ops Team/ }).click()
  await page.getByRole('menuitem', { name: 'Sign out' }).click()
  await expect(page).toHaveURL(/\/login/)

  const old = await playwright.request.newContext({ baseURL: BASE, extraHTTPHeaders: { Cookie: `${session?.name}=${session?.value}` } })
  const res = await old.get('/api/v1/auth/me')
  expect(res.status()).toBe(401)
  await old.dispose()
  // And a page needing a session goes to sign in, remembering where it was.
  await page.goto('/topics/alerts')
  await expect(page).toHaveURL(/\/login\?next=%2Ftopics%2Falerts/)
  await signIn(page)
  await page.goto('/login?next=%2Ftopics%2Falerts')
  await expect(page).toHaveURL(/\/topics\/alerts$/)
})
