// SPDX-License-Identifier: AGPL-3.0-only

// WCAG 2.2 SC 1.4.11, Non-text Contrast, measured on a page (the RC1
// review, item 6): every visible form control's boundary, and the focus
// indicator it shows, at least 3:1 against what is behind it. axe does not
// check this by default. layout.spec.ts runs it on every route, both themes,
// desktop and phone width.
//
// How it measures, in the page (controlContrast):
// - The controls: input (but type=hidden), select, textarea, button, a link
//   drawn as a button (a.btn), and the ARIA roles button, switch, checkbox,
//   radio, combobox, slider and spinbutton.
// - The colour behind a control: the background colours of its ancestors,
//   from the browser's canvas (white, or Chromium's #121212 for a dark
//   colour scheme) through html and body down to its parent, each laid
//   over the one before by its alpha. Skirl draws no gradient or picture
//   behind a control (docs/SPEC.md, section 11).
// - Its boundary: each side's border that is drawn (width above 0, a style
//   other than none, a colour not fully transparent), laid over the
//   control's own fill; the lowest side counts. With no border of its own,
//   the border of the group it sits in, when that group is bordered all
//   round and holds only controls (a segmented choice, such as the theme;
//   the chosen segment's fill shows which, with bold text). Else its own
//   fill, when that differs from what is behind it.
// - A checkbox or radio the browser draws (appearance auto) has no border
//   in CSS: the page marks it, and contrastProblems scrolls it to the
//   middle of the window, takes a screenshot of it and 2 px around it
//   (deviceScaleFactor 1) and reads the pixels of the middle third of each
//   edge, from those 2 px to its own outer two rows; per edge the pixel
//   furthest from what is behind it, and the lowest edge counts. Ticked, that edge is the accent-color fill. One
//   another layer covers (a sheet or a dialog over the page) is not
//   sampled: its pixels there are the layer's.
// - Its focus indicator: the control is focused as from the keyboard
//   (focus({ focusVisible: true })), and its outline, laid over what is
//   behind it (an outline drawn inside, with a negative offset, over the
//   control's own fill), must reach 3:1 as well.
//
// Left out, and why:
// - Disabled controls (:disabled, aria-disabled): WCAG exempts inactive
//   components.
// - Controls not drawn: display none, visibility hidden, no box, opacity 0,
//   inert or inside a closed dialog. A checkbox or radio kept out of sight
//   for keyboards and screen readers is measured by the label that shows
//   it instead (the quiet hours' days).
// - Controls with no boundary at all, neither border, fill nor bordered
//   group: a text button, such as a ghost button or a whole message row.
//   Their text identifies them, and axe checks its contrast (1.4.3). Their
//   focus indicator is still measured.
// - Hover: the resting state is measured, the pointer away. A hovered
//   control's boundary (control-hover) is further from every background
//   than control-line, in both themes (tokens.css).
// - Opacity between 0 and 1 is not laid over: Skirl uses it only on
//   disabled buttons, left out above.

import type { Page } from '@playwright/test'
import { inflateSync } from 'node:zlib'

type RGB = [number, number, number]

/** What the page finds: what is wrong, and the browser-drawn checkboxes and radios to sample. */
export type ControlScan = { problems: string[]; native: { probe: string; name: string; behind: RGB }[]; measured: number }

/**
 * In the page (page.evaluate): every control's boundary and focus
 * indicator against what is behind it. Self-contained.
 */
export function controlContrast(): ControlScan {
  type RGBA = [number, number, number, number]
  const problems: string[] = []
  const native: ControlScan['native'] = []
  let measured = 0
  const parse = (c: string): RGBA => {
    const m = /^rgba?\(([\d.]+),\s*([\d.]+),\s*([\d.]+)(?:,\s*([\d.]+))?\)$/.exec(c.trim())
    if (!m) throw new Error(`a colour this check cannot read: ${c}`)
    return [Number(m[1]), Number(m[2]), Number(m[3]), m[4] === undefined ? 1 : Number(m[4])]
  }
  const over = (top: RGBA, under: RGB): RGB => [0, 1, 2].map((i) => top[i] * top[3] + under[i] * (1 - top[3])) as RGB
  const lum = (c: RGB) => {
    const [r, g, b] = c.map((v) => {
      const s = v / 255
      return s <= 0.04045 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4
    })
    return 0.2126 * r + 0.7152 * g + 0.0722 * b
  }
  const ratio = (a: RGB, b: RGB) => {
    const [x, y] = [lum(a), lum(b)]
    return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05)
  }
  const hex = (c: RGB) => `#${c.map((v) => Math.round(v).toString(16).padStart(2, '0')).join('')}`
  const name = (el: Element) => {
    const cls = typeof el.className === 'string' && el.className.trim() ? `.${el.className.trim().split(/\s+/).join('.')}` : ''
    const type = el instanceof HTMLInputElement ? `[type=${el.type}]` : ''
    const labelled = el.getAttribute('aria-label') ?? ((el as HTMLInputElement).labels?.[0]?.innerText || (el as HTMLElement).innerText || el.getAttribute('placeholder') || '')
    const label = labelled.trim().split('\n')[0].slice(0, 40)
    return `<${el.tagName.toLowerCase()}${type}${cls}>${label ? ` "${label}"` : ''}`
  }
  // The browser's canvas, with html's background over it. (Without one of
  // its own, html takes body's for the canvas, and body over it changes
  // nothing.)
  const canvas: RGB = getComputedStyle(document.documentElement).colorScheme.includes('dark') ? [18, 18, 18] : [255, 255, 255]
  const root = over(parse(getComputedStyle(document.documentElement).backgroundColor), canvas)
  /** The colour behind el: its ancestors' backgrounds, body's too, laid one over the other from the root down. */
  const behind = (el: Element): RGB => {
    const layers: RGBA[] = []
    for (let a = el.parentElement; a && a !== document.documentElement; a = a.parentElement) layers.push(parse(getComputedStyle(a).backgroundColor))
    return layers.reduceRight<RGB>((under, top) => over(top, under), root)
  }
  const drawn = (el: Element) => {
    if (el.getClientRects().length === 0 || el.closest('[inert], template, dialog:not([open])')) return false
    const r = el.getBoundingClientRect()
    if (r.width < 2 || r.height < 2) return false
    if (getComputedStyle(el).visibility !== 'visible') return false
    for (let a: Element | null = el; a; a = a.parentElement) if (Number(getComputedStyle(a).opacity) === 0) return false
    return true
  }
  const disabled = (el: Element) => el.matches(':disabled') || el.closest('[aria-disabled="true"]') !== null
  const SIDES = ['Top', 'Right', 'Bottom', 'Left'] as const
  /** The colours of the borders that are drawn, laid over the box's own fill. */
  const borders = (el: Element, fill: RGB): RGB[] => {
    const cs = getComputedStyle(el)
    const out: RGB[] = []
    for (const s of SIDES) {
      const width = parseFloat(cs.getPropertyValue(`border-${s.toLowerCase()}-width`))
      const style = cs.getPropertyValue(`border-${s.toLowerCase()}-style`)
      const color = parse(cs.getPropertyValue(`border-${s.toLowerCase()}-color`))
      if (width > 0 && style !== 'none' && style !== 'hidden' && color[3] > 0) out.push(over(color, fill))
    }
    return out
  }
  const same = (a: RGB, b: RGB) => a.every((v, i) => Math.abs(v - b[i]) < 0.5)
  const CONTROLS = 'input:not([type=hidden]), select, textarea, button, a.btn, [role=button], [role=switch], [role=checkbox], [role=radio], [role=combobox], [role=slider], [role=spinbutton]'
  let n = 0

  /** The boundary that identifies face, against what is behind it; null when it has none (text only). */
  const boundary = (face: Element): { ratio: number; what: string } | null => {
    const back = behind(face)
    const fill = over(parse(getComputedStyle(face).backgroundColor), back)
    const edges = borders(face, fill)
    if (edges.length > 0) {
      const worst = edges.reduce((a, b) => (ratio(a, back) <= ratio(b, back) ? a : b))
      return { ratio: ratio(worst, back), what: `border ${hex(worst)} on ${hex(back)}` }
    }
    const group = face.parentElement
    if (group && [...group.children].every((c) => c.matches(CONTROLS))) {
      const gBack = behind(group)
      const gEdges = borders(group, over(parse(getComputedStyle(group).backgroundColor), gBack))
      if (gEdges.length === 4) {
        const worst = gEdges.reduce((a, b) => (ratio(a, gBack) <= ratio(b, gBack) ? a : b))
        return { ratio: ratio(worst, gBack), what: `its group's border ${hex(worst)} on ${hex(gBack)}` }
      }
    }
    if (!same(fill, back)) return { ratio: ratio(fill, back), what: `fill ${hex(fill)} on ${hex(back)}` }
    return null
  }

  const before = document.activeElement
  for (const el of document.querySelectorAll(CONTROLS)) {
    if (disabled(el)) continue
    const check = el instanceof HTMLInputElement && (el.type === 'checkbox' || el.type === 'radio')
    let face: Element = el
    if (!drawn(el)) {
      const label = check ? el.closest('label') : null
      if (!label || !drawn(label)) continue
      face = label
    }
    if (face === el && check && getComputedStyle(el).appearance !== 'none') {
      const probe = String(n++)
      el.setAttribute('data-contrast-probe', probe)
      native.push({ probe, name: name(el), behind: behind(el) })
    } else {
      const b = boundary(face)
      if (b) {
        measured++
        if (b.ratio < 3) problems.push(`${name(face)}: ${b.what}, ${b.ratio.toFixed(2)}:1`)
      }
    }
    // The focus indicator, as the keyboard shows it.
    ;(el as HTMLElement).focus({ preventScroll: true, focusVisible: true } as FocusOptions)
    if (document.activeElement !== el) continue
    const ring = face
    const cs = getComputedStyle(ring)
    if (cs.outlineStyle === 'none' || parseFloat(cs.outlineWidth) === 0) {
      problems.push(`${name(el)}: no focus outline`)
      continue
    }
    const under = parseFloat(cs.outlineOffset) < 0 ? over(parse(cs.backgroundColor), behind(ring)) : behind(ring)
    const ringColor = over(parse(cs.outlineColor), under)
    const r = ratio(ringColor, under)
    if (r < 3) problems.push(`${name(el)}: focus outline ${hex(ringColor)} on ${hex(under)}, ${r.toFixed(2)}:1`)
  }
  ;(document.activeElement as HTMLElement | null)?.blur()
  if (before instanceof HTMLElement && before !== document.body) before.focus({ preventScroll: true })
  return { problems, native, measured }
}

/** A PNG's pixels (8-bit RGB or RGBA, not interlaced: what Chromium's screenshots are). */
export function decodePng(png: Buffer): { width: number; height: number; at: (x: number, y: number) => RGB } {
  let p = 8
  let width = 0
  let height = 0
  let channels = 0
  const data: Buffer[] = []
  while (p < png.length) {
    const len = png.readUInt32BE(p)
    const type = png.toString('ascii', p + 4, p + 8)
    const body = png.subarray(p + 8, p + 8 + len)
    if (type === 'IHDR') {
      width = body.readUInt32BE(0)
      height = body.readUInt32BE(4)
      if (body[8] !== 8 || body[12] !== 0 || (body[9] !== 2 && body[9] !== 6)) throw new Error('a PNG this decoder does not read')
      channels = body[9] === 6 ? 4 : 3
    }
    if (type === 'IDAT') data.push(body)
    p += 12 + len
  }
  const raw = inflateSync(Buffer.concat(data))
  const stride = width * channels
  const out = Buffer.alloc(stride * height)
  for (let y = 0; y < height; y++) {
    const filter = raw[y * (stride + 1)]
    for (let x = 0; x < stride; x++) {
      const a = x >= channels ? out[y * stride + x - channels] : 0
      const b = y > 0 ? out[(y - 1) * stride + x] : 0
      const c = x >= channels && y > 0 ? out[(y - 1) * stride + x - channels] : 0
      let v = raw[y * (stride + 1) + 1 + x]
      if (filter === 1) v += a
      else if (filter === 2) v += b
      else if (filter === 3) v += (a + b) >> 1
      else if (filter === 4) {
        const pa = Math.abs(b - c)
        const pb = Math.abs(a - c)
        const pc = Math.abs(a + b - 2 * c)
        v += pa <= pb && pa <= pc ? a : pb <= pc ? b : c
      }
      out[y * stride + x] = v & 255
    }
  }
  return { width, height, at: (x, y) => [out[(y * width + x) * channels], out[(y * width + x) * channels + 1], out[(y * width + x) * channels + 2]] }
}

const lum = (c: RGB) => {
  const [r, g, b] = c.map((v) => {
    const s = v / 255
    return s <= 0.04045 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4
  })
  return 0.2126 * r + 0.7152 * g + 0.0722 * b
}
const ratio = (a: RGB, b: RGB) => (Math.max(lum(a), lum(b)) + 0.05) / (Math.min(lum(a), lum(b)) + 0.05)
const hex = (c: RGB) => `#${c.map((v) => Math.round(v).toString(16).padStart(2, '0')).join('')}`

/**
 * The boundary of a checkbox or radio the browser drew, from its pixels:
 * the lowest edge's best pixel. png is the control with margin px of what
 * is around it on each side.
 */
export function sampledBoundary(png: Buffer, back: RGB, margin = 0): { ratio: number; color: RGB } {
  const img = decodePng(png)
  let worst: { ratio: number; color: RGB } = { ratio: Infinity, color: back }
  // The control's own box is the picture less margin on each side.
  const [w, h] = [img.width - 2 * margin, img.height - 2 * margin]
  const [x0, x1] = [margin + Math.floor(w / 3), margin + Math.ceil((2 * w) / 3)]
  const [y0, y1] = [margin + Math.floor(h / 3), margin + Math.ceil((2 * h) / 3)]
  const edges: [number, number][][] = [[], [], [], []]
  // From the picture's edge: the margin outside the box, and its outer two rows.
  for (let d = 0; d < margin + 2; d++) {
    for (let x = x0; x < x1; x++) {
      edges[0].push([x, d])
      edges[1].push([x, img.height - 1 - d])
    }
    for (let y = y0; y < y1; y++) {
      edges[2].push([d, y])
      edges[3].push([img.width - 1 - d, y])
    }
  }
  for (const edge of edges) {
    let best: { ratio: number; color: RGB } = { ratio: 0, color: back }
    for (const [x, y] of edge) {
      const c = img.at(x, y)
      const r = ratio(c, back)
      if (r > best.ratio) best = { ratio: r, color: c }
    }
    if (best.ratio < worst.ratio) worst = best
  }
  return worst
}

/** How much of what is around a checkbox or radio its picture takes in, in px. */
const MARGIN = 2

/**
 * Every control's boundary and focus indicator on the page: what is under
 * 3:1, in words, and how many controls were measured from their styles and
 * from their pixels.
 */
export async function contrastProblems(page: Page): Promise<{ problems: string[]; measured: number; sampled: number }> {
  // Nothing hovered: the resting state is measured.
  await page.mouse.move(0, 0)
  const scrolled = await page.evaluate(() => [window.scrollX, window.scrollY])
  const scan = await page.evaluate(controlContrast)
  const problems = [...scan.problems]
  let sampled = 0
  for (const n of scan.native) {
    const box = page.locator(`[data-contrast-probe="${n.probe}"]`)
    // In the middle of the window, so nothing fixed (a phone's tab bar) is
    // over it. Under a sheet or a dialog, its pixels are the layer's: not
    // sampled.
    const covered = await box.evaluate((el) => {
      el.scrollIntoView({ block: 'center', inline: 'center' })
      const r = el.getBoundingClientRect()
      const top = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2)
      return top !== el && !(top && el.closest('label')?.contains(top))
    })
    if (covered) continue
    const bb = await box.boundingBox()
    if (!bb) continue
    sampled++
    // With MARGIN px around it: a box at a fraction of a pixel is drawn
    // across the pixels on either side, and its edge is still in the picture.
    const [x, y] = [Math.floor(bb.x) - MARGIN, Math.floor(bb.y) - MARGIN]
    const clip = { x, y, width: Math.ceil(bb.x + bb.width) + MARGIN - x, height: Math.ceil(bb.y + bb.height) + MARGIN - y }
    const shot = async () => sampledBoundary(await page.screenshot({ clip, animations: 'disabled', caret: 'hide', scale: 'css' }), n.behind, MARGIN)
    let b = await shot()
    // Once more after two frames: a picture taken while the page was still
    // painting (a machine under load) is not the control's edge; a low
    // contrast is still low.
    if (b.ratio < 3) {
      await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))))
      b = await shot()
    }
    if (b.ratio < 3) problems.push(`${n.name}: drawn edge ${hex(b.color)} on ${hex(n.behind)}, ${b.ratio.toFixed(2)}:1`)
  }
  // The page as it was: the marks gone, scrolled back where it was.
  await page.evaluate(([x, y]) => {
    for (const el of document.querySelectorAll('[data-contrast-probe]')) el.removeAttribute('data-contrast-probe')
    window.scrollTo(x, y)
  }, scrolled)
  return { problems: [...new Set(problems)], measured: scan.measured, sampled }
}
