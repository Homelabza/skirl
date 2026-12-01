// SPDX-License-Identifier: AGPL-3.0-only

// A tag's emoji is seen in either theme (the polish round, docs/specs/P1.md:
// Help → Message features: heavy_check_mark's ✔️ was nearly invisible in
// the dark theme, in Help and in the inbox alike). Measured from its pixels,
// as the emoji font drew it: the pixel furthest from what is behind it must
// reach 3:1 (WCAG 2.2 SC 1.4.11, a graphical object); and a mark shown in
// its text form (web/src/lib/emojiText.ts) must take the text's colour.
//
// What it measures: every emoji in front of a message's title (.row-emoji:
// the inbox, a message's own page, a template's preview), and every emoji
// that is a help table's cell (Help → Message features), each on its own:
// scrolled to the middle of the window, a screenshot of its glyph's box
// (scale css), its pixels against the colour behind it (the first
// background colour of its ancestors). Nothing on the page is changed.

import type { Page } from '@playwright/test'
import { decodePng } from './contrastChecks.ts'

type RGB = [number, number, number]

const lum = (c: RGB) => {
  const [r, g, b] = c.map((v) => {
    const s = v / 255
    return s <= 0.04045 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4
  })
  return 0.2126 * r + 0.7152 * g + 0.0722 * b
}
const ratio = (a: RGB, b: RGB) => (Math.max(lum(a), lum(b)) + 0.05) / (Math.min(lum(a), lum(b)) + 0.05)

type Found = { emoji: string; text: boolean; color: RGB; behind: RGB; box: { x: number; y: number; width: number; height: number } | null }

/**
 * In the page: the n-th tag emoji (counted as below), scrolled to the middle
 * of the window, with its box there and the colours around it; with n -1,
 * how many there are.
 */
function nthEmoji(n: number): { count: number; found: Found | null } {
  const PICTURE = /\p{Extended_Pictographic}/u
  const parse = (c: string): [number, number, number, number] => {
    const m = /^rgba?\(([\d.]+),\s*([\d.]+),\s*([\d.]+)(?:,\s*([\d.]+))?\)$/.exec(c.trim())
    return m ? [Number(m[1]), Number(m[2]), Number(m[3]), m[4] === undefined ? 1 : Number(m[4])] : [0, 0, 0, 0]
  }
  const behind = (el: Element): RGB => {
    for (let a: Element | null = el; a; a = a.parentElement) {
      const c = parse(getComputedStyle(a).backgroundColor)
      if (c[3] > 0) return [c[0], c[1], c[2]]
    }
    return matchMedia('(prefers-color-scheme: dark)').matches ? [18, 18, 18] : [255, 255, 255]
  }
  const graphemes = (t: string) => [...new Intl.Segmenter().segment(t)]
  const holders = [...document.querySelectorAll('.row-emoji, .help-md td')].filter((el) => {
    const r = el.getBoundingClientRect()
    if (r.width === 0 && r.height === 0) return false
    if (el.matches('.row-emoji')) return true
    const t = el.textContent?.trim() ?? ''
    return t !== '' && graphemes(t).length === 1 && PICTURE.test(t)
  })
  let i = 0
  for (const el of holders) {
    const walk = document.createTreeWalker(el, NodeFilter.SHOW_TEXT)
    for (let node = walk.nextNode(); node; node = walk.nextNode()) {
      for (const g of graphemes(node.textContent ?? '')) {
        if (!PICTURE.test(g.segment)) continue
        if (i++ !== n) continue
        el.scrollIntoView({ block: 'center', inline: 'center' })
        const r = document.createRange()
        r.setStart(node, g.index)
        r.setEnd(node, g.index + g.segment.length)
        const b = r.getBoundingClientRect()
        const parent = node.parentElement ?? el
        const c = parse(getComputedStyle(parent).color)
        return {
          count: -1,
          found: { emoji: g.segment, text: g.segment.endsWith('\uFE0E'), color: [c[0], c[1], c[2]], behind: behind(parent), box: b.width > 0 ? { x: b.x, y: b.y, width: b.width, height: b.height } : null },
        }
      }
    }
  }
  return { count: i, found: null }
}

/**
 * Every tag emoji on the page under 3:1 against what is behind it, from its
 * pixels, or in its text form without the text's colour; and how many were
 * measured.
 */
export async function emojiProblems(page: Page): Promise<{ problems: string[]; measured: number }> {
  const scrolled = await page.evaluate(() => [window.scrollX, window.scrollY])
  const { count } = await page.evaluate(nthEmoji, -1)
  const problems: string[] = []
  const name = (e: string) => `${e} (${[...e].map((c) => `U+${c.codePointAt(0)?.toString(16).toUpperCase().padStart(4, '0')}`).join(' ')})`
  let measured = 0
  for (let n = 0; n < count; n++) {
    const { found: m } = await page.evaluate(nthEmoji, n)
    if (!m?.box) continue
    measured++
    const [x, y] = [Math.floor(m.box.x), Math.floor(m.box.y)]
    const clip = { x, y, width: Math.ceil(m.box.x + m.box.width) - x, height: Math.ceil(m.box.y + m.box.height) - y }
    const img = decodePng(await page.screenshot({ clip, animations: 'disabled', caret: 'hide', scale: 'css' }))
    let best = 1
    for (let py = 0; py < img.height; py++) for (let px = 0; px < img.width; px++) best = Math.max(best, ratio(img.at(px, py), m.behind))
    if (best < 3) problems.push(`the emoji ${name(m.emoji)} is drawn at ${best.toFixed(2)}:1 against what is behind it, under 3:1`)
    if (m.text && ratio(m.color, m.behind) < 4.5) problems.push(`the emoji ${name(m.emoji)}, in its text form, is in a colour at ${ratio(m.color, m.behind).toFixed(2)}:1`)
  }
  await page.evaluate(([sx, sy]) => window.scrollTo(sx, sy), scrolled)
  return { problems, measured }
}
