// SPDX-License-Identifier: AGPL-3.0-only

// The M6b message features in the browser (docs/specs/M6b.md, "Tests"):
// attachments first; the later sections add theirs below.
import { execFile } from 'node:child_process'
import { mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { promisify } from 'node:util'
import { BASE, createToken, expect, row, signIn, startEndpoint, test, watch } from './helpers.ts'

test.describe.configure({ mode: 'serial' })

const run = promisify(execFile)

// A 2×2 PNG: something a browser actually decodes.
const PNG = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAAAIAAAACCAYAAABytg0kAAAAFklEQVR4nGP8z8Dwn4GBgYGJAQoAAAD//wMAEgQB/0cCm8kAAAAASUVORK5CYII=',
  'base64',
)
const dir = mkdtempSync(join(tmpdir(), 'skirl-e2e-files-'))
const pngPath = join(dir, 'door.png')
writeFileSync(pngPath, PNG)

test('an image attached in the composer shows in the opened message', async ({ page }) => {
  await signIn(page)
  await page.goto('/topics/m6b-files')
  // A topic made by its first message: the composer on Topics.
  await page.goto('/topics?new=1')
  await page.getByLabel('Topic', { exact: true }).fill('m6b-files')
  await page.getByLabel('Text', { exact: true }).fill('Someone at the door')
  await page.locator('.composer input[type=file]').setInputFiles(pngPath)
  await expect(page.getByText('door.png')).toBeVisible()
  await page.getByRole('button', { name: 'Send' }).click()
  await expect(page).toHaveURL(/\/topics\/m6b-files$/)
  const r = row(page, 'Someone at the door')
  await r.getByRole('button', { name: /Someone at the door/ }).click()
  const img = r.getByRole('img', { name: 'door.png' })
  await expect(img).toBeVisible()
  // Fetched with the session, which must still be able to read the topic (SEC3 AUTHZ7).
  await expect(img).toHaveAttribute('src', /^\/api\/v1\/files\/[a-z2-7]{32}\.png$/)
  // Decoded: the server sent the picture, inline, to the page.
  await expect.poll(() => img.evaluate((el) => (el as HTMLImageElement).naturalWidth)).toBe(2)
  await expect(r.getByRole('link', { name: 'door.png, open full size' })).toHaveAttribute('target', '_blank')
})

test('a file uploaded with curl -T arrives with its file', async ({ page }) => {
  await signIn(page)
  const token = await createToken(page.request, 'curl upload', { topic: 'm6b-files' })
  // As a script would: curl -T uploads the file as the body (PUT).
  const { stdout } = await run('curl', ['-sS', '--fail-with-body', '-T', pngPath, '-H', `Authorization: Bearer ${token}`, '-H', 'Filename: camera.png', `${BASE}/m6b-files`])
  const sent = JSON.parse(stdout) as { attachment: { name: string; url: string } }
  expect(sent.attachment.name).toBe('camera.png')
  await page.goto('/topics/m6b-files')
  const r = row(page, 'You received a file: camera.png')
  await r.getByRole('button', { name: /camera\.png/ }).click()
  await expect(r.getByRole('img', { name: 'camera.png' })).toBeVisible()
})

test('an uploaded .html downloads instead of opening', async ({ page }) => {
  await signIn(page)
  const token = await createToken(page.request, 'html upload', { topic: 'm6b-files' })
  const res = await page.request.put(`${BASE}/m6b-files`, {
    headers: { Authorization: `Bearer ${token}`, Filename: 'evil.html' },
    data: '<!doctype html><title>evil</title><script>document.title = "ran"; alert(document.cookie)</script>',
  })
  const { attachment } = (await res.json()) as { attachment: { url: string } }
  await page.goto('/topics/m6b-files')
  const r = row(page, 'You received a file: evil.html')
  await r.getByRole('button', { name: /evil\.html/ }).click()
  await expect(r.getByText('evil.html', { exact: true })).toBeVisible()
  // The Download link downloads it.
  const [download] = await Promise.all([page.waitForEvent('download'), r.getByRole('link', { name: 'Download' }).click()])
  expect(download.suggestedFilename()).toBe('evil.html')
  // Opened directly (the app's address for it, with the session), it still
  // downloads: the browser never renders it.
  const own = `${BASE}/api/v1/files/${attachment.url.split('/file/')[1]}`
  const tab = await page.context().newPage()
  const [direct] = await Promise.all([tab.waitForEvent('download'), tab.goto(own).catch(() => null)])
  expect(direct.suggestedFilename()).toBe('evil.html')
  expect(await tab.title()).not.toBe('ran')
  await tab.close()
  // SEC1 AUTHZ7: the topic is private, so its /file/ link alone (no
  // password or token; the session cookie is never read there) opens nothing.
  expect((await page.request.get(attachment.url)).status()).toBe(401)
  // The send-only token that sent it may not read the topic, so not its files either.
  expect((await page.request.get(attachment.url, { headers: { Authorization: `Bearer ${token}` } })).status()).toBe(403)
})

// datetime-local's value for a time in this browser's zone.
function localInput(d: Date): string {
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`
}

test('a message sent for later is listed under Scheduled, and can be cancelled', async ({ page }) => {
  await signIn(page)
  await page.goto('/topics/m6b-files')
  const composer = page.locator('.topic-aside .composer')
  await composer.getByLabel('Text', { exact: true }).fill('Reminder for later')
  await composer.getByLabel('Send later').check()
  await composer.getByLabel('Send at').fill(localInput(new Date(Date.now() + 60 * 60 * 1000)))
  await composer.getByRole('button', { name: 'Schedule' }).click()
  await expect(composer.getByText(/^Scheduled for /)).toBeVisible()
  // Not in the messages: in the Scheduled list.
  await expect(row(page, 'Reminder for later')).toHaveCount(0)
  await page.getByRole('group', { name: 'Show' }).getByRole('button', { name: 'Scheduled' }).click()
  await expect(page).toHaveURL(/filter=scheduled/)
  const list = page.getByRole('list', { name: 'Scheduled messages' })
  await expect(list.getByText('Reminder for later')).toBeVisible()
  await expect(list.getByText(/^Sends /)).toBeVisible()
  await list.getByRole('button', { name: 'Cancel Reminder for later' }).click()
  await expect(page.getByText('Nothing scheduled here.')).toBeVisible()
})

test('a message scheduled 10 seconds ahead arrives in the open inbox', async ({ page }) => {
  await signIn(page)
  const token = await createToken(page.request, 'ten seconds', { topic: 'm6b-files' })
  await page.goto('/inbox')
  const res = await page.request.post(`${BASE}/m6b-files`, { headers: { Authorization: `Bearer ${token}`, In: '10s', Title: 'Ten seconds later' }, data: 'due now' })
  expect(res.status()).toBe(200)
  // Nowhere before it is due...
  await page.waitForTimeout(3000)
  await expect(row(page, 'Ten seconds later')).toHaveCount(0)
  // ...then live, unread, without a reload.
  await expect(row(page, 'Ten seconds later')).toBeVisible({ timeout: 15_000 })
  await expect(row(page, 'Ten seconds later')).toHaveClass(/is-unread/)
})

test('a message updated twice is one row, with its earlier versions', async ({ page }) => {
  await signIn(page)
  const token = await createToken(page.request, 'sequences', { topic: 'm6b-files' })
  const send = (path: string, body: string, headers: Record<string, string> = {}) =>
    page.request.post(`${BASE}/m6b-files${path}`, { headers: { Authorization: `Bearer ${token}`, Title: 'Nightly backup', ...headers }, data: body })
  await page.goto('/topics/m6b-files')
  const r = row(page, 'Nightly backup')
  expect((await send('', 'Started', { 'X-Sequence-ID': 'e2e-backup' })).status()).toBe(200)
  await expect(r).toContainText('Started')
  // Two updates on ntfy's route, live into the open page.
  expect((await send('/e2e-backup', 'Half way')).status()).toBe(200)
  expect((await send('/e2e-backup', 'Done: 12 GB')).status()).toBe(200)
  await expect(r).toContainText('Done: 12 GB')
  await expect(r).toHaveCount(1)
  // After a reload too: the server lists the newest only.
  await page.reload()
  await expect(r).toContainText('Done: 12 GB')
  await expect(r).toHaveCount(1)
  await r.getByRole('button', { name: /Nightly backup/ }).click()
  await r.getByRole('button', { name: 'Updated 2 times' }).click()
  const earlier = r.getByRole('list', { name: 'Earlier versions' })
  await expect(earlier.getByText('Half way')).toBeVisible()
  await expect(earlier.getByText('Started')).toBeVisible()
})

test('a sequence deleted with curl vanishes from an open tab', async ({ page }) => {
  await signIn(page)
  const token = await createToken(page.request, 'delete by sequence', { topic: 'm6b-files' })
  const auth = { Authorization: `Bearer ${token}` }
  const res = await page.request.post(`${BASE}/m6b-files`, { headers: { ...auth, 'X-Sequence-ID': 'e2e-gone' }, data: 'Door left open' })
  expect(res.status()).toBe(200)
  await page.goto('/inbox')
  await expect(row(page, 'Door left open')).toBeVisible()
  const del = await page.request.delete(`${BASE}/m6b-files/e2e-gone`, { headers: auth })
  expect(del.status()).toBe(200)
  expect((await del.json()).event).toBe('message_delete')
  // Gone without a reload, and after one.
  await expect(row(page, 'Door left open')).toHaveCount(0)
  await page.reload()
  await expect(page.locator('article.row').first()).toBeVisible()
  await expect(row(page, 'Door left open')).toHaveCount(0)
})

test('Markdown renders when opened, inert and within the page policy', async ({ page }) => {
  // Any CSP violation on the page is recorded.
  await page.addInitScript(() => {
    const w = window as unknown as { csp: string[]; pwned?: boolean }
    w.csp = []
    document.addEventListener('securitypolicyviolation', (e) => w.csp.push(`${e.violatedDirective} ${e.blockedURI}`))
  })
  await signIn(page)
  const token = await createToken(page.request, 'markdown', { topic: 'm6b-files' })
  const body = [
    '## Deploy **done**',
    'Took *4 minutes*, see [the log](https://ci.example/run/7) or `make deploy`.',
    '- api\n- web',
    '> all green',
    '<script>window.pwned = true</script>',
    '<img src=x onerror="window.pwned = true">',
    '[click me](javascript:window.pwned=true)',
    '![pixel](https://tracker.example/p.gif)',
    '```\nok\n```',
  ].join('\n\n')
  const res = await page.request.post(`${BASE}/m6b-files`, { headers: { Authorization: `Bearer ${token}`, Markdown: 'yes', Title: 'Release 4.2' }, data: body })
  expect((await res.json()).content_type).toBe('text/markdown')
  await page.goto('/topics/m6b-files')
  const r = row(page, 'Release 4.2')
  // Closed: the markers as sent.
  await expect(r.locator('.row-text')).toContainText('## Deploy **done**')
  await r.getByRole('button', { name: /Release 4.2/ }).click()
  const md = r.locator('.md')
  await expect(md.getByRole('heading', { name: 'Deploy done', level: 5 })).toBeVisible()
  await expect(md.locator('strong', { hasText: 'done' })).toBeVisible()
  await expect(md.getByRole('link', { name: 'the log' })).toHaveAttribute('href', 'https://ci.example/run/7')
  await expect(md.locator('li')).toHaveCount(2)
  // Hostile parts are text, or links that go nowhere harmful.
  await expect(md).toContainText('<script>window.pwned = true</script>')
  await expect(md.getByText('click me')).toBeVisible()
  await expect(md.getByRole('link', { name: 'click me' })).toHaveCount(0)
  await expect(md.locator('img, script, iframe')).toHaveCount(0)
  await expect(md.getByRole('link', { name: 'pixel' })).toHaveAttribute('href', 'https://tracker.example/p.gif')
  expect(await page.evaluate(() => (window as unknown as { pwned?: boolean }).pwned)).toBeUndefined()
  expect(await page.evaluate(() => (window as unknown as { csp: string[] }).csp)).toEqual([])
})

test('copy copies; http is run by this browser, through the worker, against a local endpoint', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'], { origin: BASE })
  const end = await startEndpoint()
  try {
    await signIn(page)
    const token = await createToken(page.request, 'actions', { topic: 'm6b-files' })
    const send = (title: string, actions: string) =>
      page.request.post(`${BASE}/m6b-files`, { headers: { Authorization: `Bearer ${token}`, Title: title, Actions: actions }, data: 'Front door' })
    await send(
      'Door actions',
      `copy, Copy code, 4711; http, Open door, ${end.url}/ok, method=PUT, headers.X-Token=abc, body=open, clear=true; broadcast, Tell phone`,
    )
    await send('Door failures', `http, No CORS, ${end.url}/nocors; http, Broken, ${end.url}/fail`)
    await page.goto('/topics/m6b-files')
    const r = row(page, 'Door actions')
    await expect(r).toHaveClass(/is-unread/)
    // Opening marks it read; make it unread again to see clear=true work.
    await r.getByRole('button', { name: /Door actions/ }).click()
    await r.getByRole('button', { name: 'More actions' }).click()
    await page.getByRole('menuitem', { name: 'Mark unread' }).click()
    await expect(r).toHaveClass(/is-unread/)

    await expect(r.getByRole('button', { name: 'Tell phone' })).toBeDisabled()
    await expect(r.getByText('Works in the Android app only')).toBeVisible()
    await r.getByRole('button', { name: 'Copy code' }).click()
    await expect(r.getByText('Copied')).toBeVisible()
    expect(await page.evaluate(() => navigator.clipboard.readText())).toBe('4711')

    // Asked first, naming the method and the address (SEC2, XSS2); nothing
    // is sent before Send request.
    await r.getByRole('button', { name: 'Open door' }).click()
    const ask = r.getByRole('group', { name: `Open door sends a PUT request to ${end.url}.` })
    await expect(ask).toBeVisible()
    await expect(ask.getByLabel(`Always allow for m6b-files and ${new URL(end.url).host} on this device`)).not.toBeChecked()
    expect(end.received).toHaveLength(0)
    await ask.getByRole('button', { name: 'Send request' }).click()
    await expect(r.getByText('Done')).toBeVisible()
    expect(end.received).toHaveLength(1)
    expect(end.received[0]).toMatchObject({ method: 'PUT', path: '/ok', body: 'open', headers: { 'x-token': 'abc', origin: BASE } })
    expect(end.received[0].headers.cookie).toBeUndefined()
    expect(end.received[0].headers.referer).toBeUndefined()
    // clear=true: read once it succeeded.
    await expect(r).toHaveClass(/is-read/)

    const f = row(page, 'Door failures')
    await f.getByRole('button', { name: /Door failures/ }).click()
    // Always allow for this topic and address: the next button there sends without asking.
    await f.getByRole('button', { name: 'No CORS' }).click()
    const asked = f.getByRole('group', { name: `No CORS sends a POST request to ${end.url}.` })
    await asked.getByLabel(`Always allow for m6b-files and ${new URL(end.url).host} on this device`).check()
    await asked.getByRole('button', { name: 'Send request' }).click()
    await expect(f.getByText(`No answer this browser may read: the address cannot be reached from here, or does not allow requests from ${BASE} (CORS).`)).toBeVisible()
    await f.getByRole('button', { name: 'Broken' }).click()
    await expect(f.getByText('Failed: the address answered 500.')).toBeVisible()
    await expect(f.locator('.action-ask')).toHaveCount(0)
  } finally {
    await end.close()
  }
})

test('pictures from other sites are links until the setting is on; then they load, over HTTPS only', async ({ browser }) => {
  // No service worker: requests go straight to the stand-in for other sites.
  const ctx = await browser.newContext({ serviceWorkers: 'block', baseURL: BASE })
  const fetched: string[] = []
  await ctx.route(/^https?:\/\/pics\.example\//, (r) => {
    fetched.push(r.request().url())
    return r.fulfill({ status: 200, contentType: 'image/png', body: PNG })
  })
  const page = await ctx.newPage()
  const setting = async (on: boolean) => {
    await page.goto('/admin/settings/pictures')
    const box = page.getByLabel('Load pictures from other sites')
    await (on ? box.check() : box.uncheck())
    await page.getByRole('button', { name: 'Save', exact: true }).click()
    await expect(page.getByText('Saved. Pages show it from their next load.')).toBeVisible()
  }
  try {
    await signIn(page)
    const token = await createToken(page.request, 'pictures', { topic: 'm6b-files' })
    const res = await page.request.post(`${BASE}/m6b-files`, {
      headers: { Authorization: `Bearer ${token}`, Title: 'Garden camera', Icon: 'https://pics.example/icon.png', Markdown: 'yes', Attach: 'https://pics.example/snap.jpg' },
      data: 'Motion at **14:02**\n\n![chart](https://pics.example/chart.png) ![plain](http://pics.example/plain.png)',
    })
    expect(res.status()).toBe(200)
    const r = row(page, 'Garden camera')

    // Off (the default): links, and the page may load no image from elsewhere.
    let doc = await page.goto('/topics/m6b-files')
    expect(doc?.headers()['content-security-policy']).toContain("img-src 'self' data:;")
    await r.getByRole('button', { name: /Garden camera/ }).click()
    await expect(r.getByRole('link', { name: 'Publisher icon' })).toHaveAttribute('href', 'https://pics.example/icon.png')
    await expect(r.locator('.md').getByRole('link', { name: 'chart' })).toBeVisible()
    await expect(r.getByRole('link', { name: 'Open link' })).toHaveAttribute('href', 'https://pics.example/snap.jpg')
    await expect(r.locator('img')).toHaveCount(0)
    expect(fetched).toEqual([])

    // On: from the next load, HTTPS pictures load; plain HTTP never.
    await setting(true)
    doc = await page.goto('/topics/m6b-files')
    expect(doc?.headers()['content-security-policy']).toContain("img-src 'self' data: https:;")
    const loaded = (img: ReturnType<typeof r.locator>) => expect.poll(() => img.evaluate((i: HTMLImageElement) => i.complete && i.naturalWidth > 0)).toBe(true)
    await loaded(r.locator('img.row-icon'))
    await r.getByRole('button', { name: /Garden camera/ }).click()
    await loaded(r.locator('.md img'))
    await expect(r.locator('.md img')).toHaveAttribute('src', 'https://pics.example/chart.png')
    await expect(r.locator('.md').getByRole('link', { name: 'plain' })).toBeVisible()
    await loaded(r.getByRole('img', { name: 'snap.jpg' }))
    expect([...new Set(fetched)].sort()).toEqual(['https://pics.example/chart.png', 'https://pics.example/icon.png', 'https://pics.example/snap.jpg'])
  } finally {
    await setting(false)
    await ctx.close()
  }
})

// docs/specs/M6b.md, "Screenshots": 1440 in both themes, the opened message
// at 390 too. Written to e2e-results/screenshots/m6b-*.png.
for (const theme of ['light', 'dark'] as const) {
  test(`screenshots, ${theme}`, async ({ browser }) => {
    const ctx = await browser.newContext({ viewport: { width: 1440, height: 1000 }, colorScheme: theme, deviceScaleFactor: 1 })
    await ctx.addInitScript((t) => {
      try {
        localStorage.setItem('skirl.theme', t)
      } catch {
        /* not the app's document */
      }
    }, theme)
    const problems = await watch(ctx)
    const page = await ctx.newPage()
    const shot = async (name: string) => {
      await page.mouse.move(0, 0)
      await page.screenshot({ path: `e2e-results/screenshots/m6b-${name}-${theme}.png` })
    }
    await signIn(page)
    const tp = `m6b-shots-${theme}`
    const token = await createToken(page.request, `shots ${theme}`)
    const auth = { Authorization: `Bearer ${token}` }
    // A picture on this server for the Markdown, then the message: Markdown
    // with that picture, a file row and three actions.
    const picture = readFileSync(join(import.meta.dirname, '..', 'public', 'icons', 'icon-192.png'))
    const pic = await page.request.put(`${BASE}/${tp}`, { headers: { ...auth, Filename: 'front-door.png' }, data: picture })
    const picURL = ((await pic.json()) as { attachment: { url: string } }).attachment.url
    const md = [
      '### Deploy finished',
      `Release **4.2.0** is live on \`prod-eu\`. ![Camera at the gate](${new URL(picURL).pathname})`,
      '- api: 14 pods\n- web: 6 pods',
      '> Rollback window closes at 18:00.',
    ].join('\n\n')
    const pdf = Buffer.from('%PDF-1.4\n1 0 obj << /Type /Catalog >> endobj\ntrailer << /Root 1 0 R >>\n%%EOF\n')
    const res = await page.request.put(`${BASE}/${tp}?message=${encodeURIComponent(md)}`, {
      headers: {
        ...auth,
        Title: 'Release 4.2.0',
        Filename: 'release-notes.pdf',
        Markdown: 'yes',
        Tags: 'rocket,prod',
        Actions: 'view, Open dashboard, https://grafana.example/d/deploys; copy, Copy version, 4.2.0; http, Roll back, https://deploy.example/rollback, clear=true',
      },
      data: pdf,
    })
    expect(res.status()).toBe(200)
    await page.request.post(`${BASE}/${tp}`, { headers: { ...auth, Title: 'Backup in 2 hours', In: '2h' }, data: 'Nightly offsite backup.' })

    // The opened message, at 1440 and at 390.
    await page.goto(`/topics/${tp}`)
    const r = row(page, 'Release 4.2.0')
    await r.getByRole('button', { name: /Release 4.2.0/ }).click()
    await expect(r.locator('.md img')).toBeVisible()
    await expect(r.getByText('release-notes.pdf')).toBeVisible()
    await shot('opened-1440')
    await page.setViewportSize({ width: 390, height: 1100 })
    await expect(r.locator('.md img')).toBeVisible()
    await shot('opened-390')
    await page.setViewportSize({ width: 1440, height: 1000 })

    // The composer with "Send later" and an attachment.
    const composer = page.locator('.topic-aside .composer')
    await composer.getByLabel('Text', { exact: true }).fill('Maintenance window starts')
    await composer.locator('input[type=file]').setInputFiles({ name: 'runbook.pdf', mimeType: 'application/pdf', buffer: pdf })
    await composer.getByLabel('Send later').check()
    await composer.getByLabel('Send at').fill('2026-11-26T09:30')
    await composer.getByLabel('Send at').blur()
    await shot('composer-1440')

    // The Scheduled filter.
    await page.getByRole('group', { name: 'Show' }).getByRole('button', { name: 'Scheduled' }).click()
    await expect(page.getByRole('list', { name: 'Scheduled messages' }).getByText('Backup in 2 hours')).toBeVisible()
    await shot('scheduled-1440')

    // Quiet hours, on.
    const q = await page.request.put('/api/v1/push/quiet-hours', {
      data: { enabled: true, from: '22:00', to: '07:00', days: [1, 2, 3, 4, 5], timezone: 'Europe/Berlin', min_priority: 5 },
    })
    expect(q.status()).toBe(200)
    await page.goto('/settings/quiet-hours')
    await page.getByRole('region', { name: 'Quiet hours' }).scrollIntoViewIfNeeded()
    await shot('quiet-hours-1440')
    await page.request.put('/api/v1/push/quiet-hours', { data: { enabled: false, from: '22:00', to: '07:00', days: [1, 2, 3, 4, 5], timezone: 'Europe/Berlin', min_priority: 5 } })
    await ctx.close()
    expect(problems).toEqual([])
  })
}

// docs/specs/M6c.md, carried over: on a phone the topic's notification
// settings sit behind one button; desktop is unchanged.
test('on a phone, a topic header has one Notifications button that opens a sheet', async ({ browser }) => {
  const ctx = await browser.newContext({ baseURL: BASE, viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true })
  const page = await ctx.newPage()
  try {
    await signIn(page)
    expect((await page.request.put('/api/v1/topics/m6b-files/subscription', { data: {} })).status()).toBeLessThan(300)
    await page.goto('/topics/m6b-files')
    const header = page.locator('.topic-header')
    const open = header.getByRole('button', { name: /^Notifications/ })
    await expect(open).toBeVisible()
    await expect(header.getByRole('button', { name: 'Unsubscribe' })).toHaveCount(0)
    await expect(header.getByLabel('Notify me from priority')).toHaveCount(0)
    // One row between the title block and the tabs.
    const box = await open.boundingBox()
    expect(box?.height ?? 0).toBeLessThan(60)
    await page.mouse.move(0, 0)
    await page.screenshot({ path: 'e2e-results/screenshots/m6c-topic-header-390.png' })

    await open.click()
    const sheet = page.getByRole('dialog', { name: 'Notifications' })
    await expect(sheet).toBeVisible()
    await sheet.getByLabel('Notify me from priority').selectOption('4')
    await expect(sheet.getByLabel('Notify me from priority')).toHaveValue('4')
    // Settled: no opening animation still running.
    await expect.poll(() => sheet.evaluate((e) => e.getAnimations().length)).toBe(0)
    await page.screenshot({ path: 'e2e-results/screenshots/m6c-topic-sheet-390.png' })
    await sheet.getByRole('button', { name: 'Done' }).click()
    await expect(sheet).toHaveCount(0)
    // (While the sheet is open the page behind it is inert.)
    await expect(open).toContainText('From priority 4')
    await open.click()
    await page.getByRole('dialog', { name: 'Notifications' }).getByLabel('Notify me from priority').selectOption('1')
    await page.getByRole('dialog', { name: 'Notifications' }).getByRole('button', { name: 'Done' }).click()

    // Desktop: as before.
    await page.setViewportSize({ width: 1440, height: 900 })
    await expect(header.getByRole('button', { name: /^Notifications/ })).toHaveCount(0)
    await expect(header.getByLabel('Notify me from priority')).toBeVisible()
    await expect(header.getByRole('button', { name: 'Unsubscribe' })).toBeVisible()
  } finally {
    await ctx.close()
  }
})
