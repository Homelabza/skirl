// SPDX-License-Identifier: AGPL-3.0-only

// Setup step 5, the phone link, on a server with no public address saved
// (the layout test's). The QR code is made by the server from the public
// address (/api/v1/setup/qr.svg); without one it answers 404, 40470, in
// JSON, and the step drew that answer as a broken image. Now it draws no
// image, says what is missing, and its button goes to step 2.

import { expect, type Page } from '@playwright/test'

/**
 * Opens step 5 (open: goes to a path and waits until it has drawn), runs
 * the page's checks there (check), and says what is wrong: an image that
 * did not load, no word of the missing address, or a button that does not
 * go to step 2, Public address.
 */
export async function phoneLinkProblems(
  page: Page,
  open: (page: Page, path: string) => Promise<void>,
  check: (page: Page, where: string) => Promise<string[]>,
): Promise<string[]> {
  const where = '/setup?step=5'
  const qr = await page.request.get('/api/v1/setup/qr.svg')
  const code = qr.status() === 404 ? ((await qr.json()) as { code?: number }).code : undefined
  if (code !== 40470) return [`${where}: the server answers ${qr.status()} for the QR code; this check is for a server with no public address (404, 40470)`]
  await open(page, where)
  const problems = await check(page, where)
  await page.waitForFunction(() => [...document.images].every((i) => i.complete))
  const broken = await page.evaluate(() => [...document.images].filter((i) => i.naturalWidth === 0).map((i) => i.getAttribute('src')))
  problems.push(...broken.map((src) => `${where}: a broken image, ${src}`))
  const note = page.getByRole('note').filter({ hasText: 'No QR code yet: it is made from the public address, which is not saved.' })
  if (!(await note.isVisible())) return [...problems, `${where}: nothing says there is no QR code without a public address`]
  await note.getByRole('button', { name: 'Go to step 2, Public address' }).click()
  // Step 2, where the address is set (a phone does not show "Setup · step 2 of 5").
  await expect(page.getByRole('heading', { level: 2, name: 'Public address' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Use this address' })).toBeVisible()
  return problems
}
