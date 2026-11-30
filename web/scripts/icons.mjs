// SPDX-License-Identifier: AGPL-3.0-only
// Renders the app icons (public/icons/*.png) from one SVG: the amber
// square mark on the dark surface (tokens.css: --ground, --accent-fill).
// Run after changing the mark: node scripts/icons.mjs. The PNGs are
// committed; the build does not run this.
import { chromium } from '@playwright/test'

const GROUND = '#0D0F12'
const ACCENT = '#FFB224'

// The mark is 40% of the icon, centred: inside the 80% safe zone of a
// maskable icon, so the same art serves both purposes.
const mark = (size, bg = GROUND, fg = ACCENT) =>
  `<svg xmlns="http://www.w3.org/2000/svg" width="${size}" height="${size}" viewBox="0 0 100 100">` +
  (bg ? `<rect width="100" height="100" fill="${bg}"/>` : '') +
  `<rect x="30" y="30" width="40" height="40" fill="${fg}"/></svg>`

const icons = [
  ['apple-touch-icon-180.png', mark(180)],
  ['icon-192.png', mark(192)],
  ['icon-512.png', mark(512)],
  ['icon-maskable-512.png', mark(512)],
  // The badge Android shows in the status bar: only its alpha counts.
  ['badge-96.png', mark(96, null, '#FFFFFF')],
]

const browser = await chromium.launch()
const page = await browser.newPage({ deviceScaleFactor: 1 })
for (const [name, svg] of icons) {
  const size = Number(svg.match(/width="(\d+)"/)[1])
  await page.setViewportSize({ width: size, height: size })
  await page.setContent(`<html><body style="margin:0;background:transparent">${svg}</body></html>`)
  await page.locator('svg').screenshot({ path: `public/icons/${name}`, omitBackground: true })
  console.log(`public/icons/${name}`)
}
await browser.close()
