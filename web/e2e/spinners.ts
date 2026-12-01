// SPDX-License-Identifier: AGPL-3.0-only

// A check's spinner is a graphic that says the check runs: its ring and its
// arc each at least 3:1 against what is behind them (WCAG 2.2 SC 1.4.11, as
// docs/SPEC.md section 11 asks of controls). In the light theme on a phone
// /setup's were a pale amber arc on a pale ring on near-white. A spinner
// shows only while a check runs, so heldSpinners holds the connection test's
// probe on /setup?step=3 while it measures.

import type { Page } from '@playwright/test'

/** In the page: every spinner's ring and arc against what is behind it. Self-contained. */
export function spinnerProblems(): { problems: string[]; measured: number } {
  type RGB = [number, number, number]
  const parse = (c: string): [number, number, number, number] => {
    const m = /^rgba?\(([\d.]+),\s*([\d.]+),\s*([\d.]+)(?:,\s*([\d.]+))?\)$/.exec(c.trim())
    if (!m) throw new Error(`a colour this check cannot read: ${c}`)
    return [Number(m[1]), Number(m[2]), Number(m[3]), m[4] === undefined ? 1 : Number(m[4])]
  }
  const over = (top: [number, number, number, number], under: RGB): RGB => [0, 1, 2].map((i) => top[i] * top[3] + under[i] * (1 - top[3])) as RGB
  const lum = (c: RGB) => {
    const [r, g, b] = c.map((v) => {
      const s = v / 255
      return s <= 0.04045 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4
    })
    return 0.2126 * r + 0.7152 * g + 0.0722 * b
  }
  const ratio = (a: RGB, b: RGB) => (Math.max(lum(a), lum(b)) + 0.05) / (Math.min(lum(a), lum(b)) + 0.05)
  const canvas: RGB = getComputedStyle(document.documentElement).colorScheme.includes('dark') ? [18, 18, 18] : [255, 255, 255]
  const behind = (el: Element): RGB => {
    const layers = []
    for (let a = el.parentElement; a; a = a.parentElement) layers.push(parse(getComputedStyle(a).backgroundColor))
    return layers.reduceRight<RGB>((under, top) => over(top, under), canvas)
  }
  const problems: string[] = []
  let measured = 0
  for (const s of document.querySelectorAll('.check-spinner')) {
    if (s.getBoundingClientRect().width === 0) continue
    measured++
    const cs = getComputedStyle(s)
    const back = behind(s)
    for (const [part, colour] of [
      ['arc', cs.borderTopColor],
      ['ring', cs.borderBottomColor],
    ] as const) {
      const r = ratio(over(parse(colour), back), back)
      if (r < 3) problems.push(`a check's spinner: its ${part} (${colour}) is ${r.toFixed(2)}:1 against what is behind it, under 3:1`)
    }
  }
  return { problems, measured }
}

/** Opens /setup?step=3 with the connection test's probe held, measures its spinners, and lets the probe go. */
export async function heldSpinners(page: Page): Promise<string[]> {
  let release = () => {}
  const held = new Promise<void>((r) => {
    release = r
  })
  const probe = /\/api\/v1\/setup\/probe$/
  await page.route(probe, async (route) => {
    await held
    await route.continue().catch(() => {})
  })
  await page.goto('/setup?step=3')
  await page.locator('.check-spinner').first().waitFor()
  await page.evaluate(() => document.fonts.ready)
  const { problems, measured } = await page.evaluate(spinnerProblems)
  release()
  await page.unroute(probe)
  return measured > 0 ? problems.map((p) => `/setup?step=3, the checks running: ${p}`) : ['/setup?step=3: no spinner to measure while the checks ran']
}
