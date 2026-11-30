// SPDX-License-Identifier: AGPL-3.0-only

// Message templates in the browser (docs/specs/M6c.md, "Tests"): an admin
// writes a custom template, previews it, publishes JSON with curl and sees
// the rendered message; then changes and deletes it.
import { BASE, createToken, curlPublish, expect, row, signIn, test, watch } from './helpers.ts'

test.describe.configure({ mode: 'serial' })

const SAMPLE = '{"app": "api", "status": "failed", "commit": "abcdef1234", "who": "ann"}'

test('an admin writes a template, previews it, and a curl publish arrives rendered', async ({ page }) => {
  await signIn(page)
  await page.goto('/admin/templates')
  await expect(page.getByRole('heading', { name: 'Templates', level: 1 })).toBeVisible()
  // The built-ins are listed; one opens on its own page, read only (T1a-ui, section 2).
  await page.getByRole('region', { name: 'Built-in templates' }).getByRole('link', { name: 'github', exact: true }).click()
  await expect(page).toHaveURL(/\/admin\/templates\/github$/)
  const builtin = page.getByRole('form', { name: 'Template github' })
  await expect(builtin.getByLabel('Event', { exact: true })).toHaveValue(/X-GitHub-Event/)
  await expect(builtin.getByLabel('Title', { exact: true })).toHaveAttribute('readonly', '')
  await expect(page.getByRole('button', { name: 'Customise' })).toBeVisible()
  await page.getByRole('link', { name: 'Back to Templates' }).click()

  await page.getByRole('button', { name: 'New template' }).click()
  await expect(page).toHaveURL(/\/admin\/templates\/new$/)
  const ed = page.getByRole('form', { name: 'Template new' })
  await ed.getByLabel('Name', { exact: true }).fill('deploys')
  await ed.getByLabel('Title', { exact: true }).fill('{{ .app }} {{ .status }}')
  await ed.getByLabel('Message', { exact: true }).fill('{{ .commit | trunc 7 }} by {{ .who }}')
  await ed.getByLabel('Priority', { exact: true }).fill('{{ if eq .status "failed" }}4{{ else }}2{{ end }}')
  await ed.getByLabel('Tags', { exact: true }).fill('{{ if eq .status "failed" }}x{{ else }}white_check_mark{{ end }}')
  await ed.getByLabel('JSON body').fill(SAMPLE)
  // The preview, as the inbox will show it.
  const preview = ed.locator('.tpl-card')
  await expect(preview).toContainText('❌ api failed')
  await expect(preview).toContainText('abcdef1 by ann')
  // A mistake says where it is.
  await ed.getByLabel('Message', { exact: true }).fill('{{ .commit | trunc 7 }} by {{ .who')
  // T1a, section 7: which part and which line, and the reason.
  await expect(ed.getByRole('alert')).toContainText('In Message, line 1: unclosed action')
  await expect(ed.getByText('Error 40043.')).toBeVisible()
  await ed.getByLabel('Message', { exact: true }).fill('{{ .commit | trunc 7 }} by {{ .who }}')
  await expect(preview).toContainText('abcdef1 by ann')
  await ed.getByRole('button', { name: 'Save' }).click()
  // Saved, it is this server's own, on its own address.
  await expect(page).toHaveURL(/\/admin\/templates\/deploys$/)
  await expect(page.getByText('Saved. In force now.')).toBeVisible()
  await page.getByRole('link', { name: 'Back to Templates' }).click()
  await expect(page.getByRole('region', { name: 'This server’s templates' }).getByRole('link', { name: 'deploys', exact: true })).toBeVisible()

  // curl with the template in the URL, as a tool's webhook would.
  const token = await createToken(page.request, 'templates')
  await curlPublish(token, 'm6c-deploys?template=deploys', SAMPLE)
  await page.goto('/topics/m6c-deploys')
  const r = row(page, /api failed/)
  await expect(r).toBeVisible()
  await expect(r).toContainText('abcdef1 by ann')
  await expect(r.locator('.row-emoji')).toHaveText('❌')

  // Changed in the browser, in force at once; then deleted.
  await page.goto('/admin/templates')
  await page.getByRole('link', { name: 'deploys', exact: true }).click()
  const saved = page.getByRole('form', { name: 'Template deploys' })
  await saved.getByLabel('Title', { exact: true }).fill('{{ .app }}: {{ .status | upper }}')
  await saved.getByRole('button', { name: 'Save' }).click()
  await expect(saved.getByText('Saved. In force now.')).toBeVisible()
  await curlPublish(token, 'm6c-deploys?template=deploys', SAMPLE)
  await page.goto('/topics/m6c-deploys')
  await expect(row(page, 'api: FAILED')).toBeVisible()
  await page.goto('/admin/templates/deploys')
  await page.getByRole('button', { name: 'Delete', exact: true }).click()
  await page.getByRole('button', { name: 'Delete for good' }).click()
  await expect(page).toHaveURL(/\/admin\/templates$/)
  await expect(page.getByRole('link', { name: 'deploys', exact: true })).toHaveCount(0)
  const gone = await page.request.post(`${BASE}/m6c-deploys?template=deploys`, { headers: { Authorization: `Bearer ${token}` }, data: SAMPLE })
  expect(gone.status()).toBe(400)
  expect((await gone.json()).code).toBe(40047)
})

for (const theme of ['light', 'dark'] as const) {
  test(`Templates screenshots, ${theme}`, async ({ browser }) => {
    const ctx = await browser.newContext({ viewport: { width: 1440, height: 1100 }, colorScheme: theme, deviceScaleFactor: 1 })
    await ctx.addInitScript((t) => {
      try {
        localStorage.setItem('skirl.theme', t)
      } catch {
        /* not the app's document */
      }
    }, theme)
    const problems = await watch(ctx)
    const page = await ctx.newPage()
    await signIn(page)
    await page.goto('/admin/templates')
    await page.getByLabel('Start from').selectOption('alertmanager')
    await page.getByRole('button', { name: 'New template' }).click()
    await expect(page).toHaveURL(/\/admin\/templates\/new\?from=alertmanager$/)
    const ed = page.getByRole('form', { name: 'Template new' })
    await ed.getByLabel('Name', { exact: true }).fill('alerts-ops')
    await expect(ed.locator('.tpl-card')).toContainText('DiskAlmostFull · nas01:9100')
    await page.mouse.move(0, 0)
    await page.screenshot({ path: `e2e-results/screenshots/m6c-templates-1440-${theme}.png` })
    await page.setViewportSize({ width: 390, height: 1400 })
    await expect(ed.locator('.tpl-card')).toBeVisible()
    await page.screenshot({ path: `e2e-results/screenshots/m6c-templates-390-${theme}.png`, fullPage: true })
    await ctx.close()
    expect(problems).toEqual([])
  })
}

// docs/specs/T1a.md, section 7: the editor explains itself, finds a
// function and puts it where the cursor was, and starts from a real message.
test('the editor explains templates, inserts a function at the cursor, and starts from an example', async ({ page }) => {
  await signIn(page)
  await page.goto('/admin/templates')
  // Each built-in has ready-made steps under Connect a system.
  await expect(page.locator('.tpl-intro').getByRole('link', { name: 'grafana', exact: true })).toHaveAttribute('href', '/connect?sender=grafana')
  await page.getByRole('button', { name: 'New template' }).click()
  const ed = page.getByRole('form', { name: 'Template new' })
  await expect(ed.getByRole('heading', { name: 'How templates work' })).toBeVisible()
  const guide = ed.locator('.tpl-help p').filter({ hasText: 'The whole guide' })
  await expect(guide.getByRole('link', { name: 'Learn more' })).toHaveAttribute('href', '/help/templates')
  await ed.getByLabel('Start from an example').selectOption('grafana')
  await expect(ed.getByLabel('JSON body')).toHaveValue(/"receiver": "skirl"/)
  const title = ed.getByLabel('Title', { exact: true })
  await title.fill('{{ .status | }}')
  await title.press('End')
  await title.press('ArrowLeft')
  await title.press('ArrowLeft')
  await ed.getByLabel('Find a function').fill('capitals')
  await ed.getByRole('button', { name: 'Insert upper' }).click()
  await expect(title).toHaveValue('{{ .status | upper }}')
  await expect(ed.locator('.tpl-card')).toContainText('FIRING')
})
