// SPDX-License-Identifier: AGPL-3.0-only

// What moves when code loaded on demand arrives: a page is opened with one
// of its chunks held back, its boxes measured, the chunk let go, and the
// boxes measured again once what it draws is there. A topic's header on a
// phone was drawn without its Notifications button (lazy, Suspense
// fallback={null}), then everything under it moved down when the button
// came. The page's context must block service workers, so that the chunk
// comes from the server, where it can be held.

import type { Locator, Page } from '@playwright/test'

type Box = { x: number; y: number; width: number; height: number }

/**
 * Opens path with the chunk named like chunk held; measures boxes once ready
 * is visible, lets the chunk go, and measures them again once arrived is
 * visible. Returns how each box moved, in words, or nothing.
 */
export async function movedWhenLoaded(page: Page, path: string, chunk: RegExp, ready: Locator, arrived: Locator, boxes: Record<string, Locator>): Promise<string[]> {
  let release = () => {}
  const held = new Promise<void>((r) => {
    release = r
  })
  let asked = false
  await page.route(chunk, async (route) => {
    asked = true
    await held
    await route.continue()
  })
  await page.goto(path)
  await ready.waitFor()
  await page.evaluate(() => document.fonts.ready.then(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)))))
  const problems: string[] = []
  if (!asked) problems.push(`${path}: ${chunk} was not asked for before the page drew, so nothing was held`)
  if (await arrived.isVisible()) problems.push(`${path}: what ${chunk} draws was there before it came`)
  const measure = async () => Object.fromEntries(await Promise.all(Object.entries(boxes).map(async ([k, l]) => [k, await l.boundingBox()] as const))) as Record<string, Box | null>
  const before = await measure()
  release()
  await arrived.waitFor()
  await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))))
  const after = await measure()
  await page.unroute(chunk)
  for (const k of Object.keys(boxes)) {
    const [a, b] = [before[k], after[k]]
    if (!a || !b) {
      problems.push(`${path}: ${k} is not drawn ${a ? 'once the chunk came' : 'before the chunk came'}`)
      continue
    }
    const moved = (['x', 'y', 'width', 'height'] as const).filter((d) => Math.abs(a[d] - b[d]) > 0.5).map((d) => `${d} ${Math.round(a[d])} → ${Math.round(b[d])}`)
    if (moved.length > 0) problems.push(`${path}: ${k} moved when ${chunk} came: ${moved.join(', ')}`)
  }
  return problems
}
