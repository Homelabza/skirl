// SPDX-License-Identifier: AGPL-3.0-only

// The layout checks of docs/specs/T1a-ui.md, section 5, run inside the page
// (page.evaluate): each function is self-contained, and returns what is
// wrong in words, or nothing.

/**
 * Sideways scrolling, content wider than its box, fields too narrow, a
 * page body that does not start at its title's left edge or runs past its
 * right margin, the same link twice in one block, a link into Help that
 * does not read "Learn more", two "Learn more" in the page's own text or
 * two to one place in a part of it, code drawn with ligatures, and a help
 * table's column narrower than its words.
 */
export function layoutProblems(opts: { desktop: boolean }): string[] {
  const problems: string[] = []
  const name = (el: Element) => {
    const cls = typeof el.className === 'string' && el.className.trim() ? `.${el.className.trim().split(/\s+/).join('.')}` : ''
    const label = el.getAttribute('aria-label') ?? (el as HTMLElement).innerText?.trim().split('\n')[0]?.slice(0, 40) ?? ''
    return `<${el.tagName.toLowerCase()}${cls}>${label ? ` "${label}"` : ''}`
  }
  // Clipped to nothing on purpose: a visually hidden table header, say.
  const clippedAway = (el: Element) => {
    for (let a: Element | null = el; a; a = a.parentElement) {
      const cs = getComputedStyle(a)
      if ((cs.clip !== 'auto' && cs.clip !== '' && cs.position === 'absolute') || /inset\(50%\)/.test(cs.clipPath)) return true
    }
    return false
  }
  const shown = (el: Element) => {
    if (el.closest('.visually-hidden, [hidden], template, dialog:not([open])') || clippedAway(el)) return false
    const r = el.getBoundingClientRect()
    if (r.width === 0 && r.height === 0) return false
    const cs = getComputedStyle(el)
    return cs.visibility !== 'hidden' && cs.display !== 'none'
  }

  // The page itself, then every box in it.
  const doc = document.scrollingElement ?? document.documentElement
  if (doc.scrollWidth > doc.clientWidth + 1) problems.push(`the page scrolls sideways (${doc.scrollWidth} px wide in ${doc.clientWidth})`)
  for (const el of document.querySelectorAll('body *')) {
    if (!(el instanceof HTMLElement) || !shown(el)) continue
    const cs = getComputedStyle(el)
    if (cs.display === 'inline' || cs.display === 'contents') continue
    // Code blocks scroll on purpose: a command is never broken over lines.
    if (el.closest('pre')) continue
    // So does a help table too wide for a phone, in a named box the
    // keyboard reaches (helpChecks.ts holds it to that); the page does not.
    if (el.matches('.help-table[role="region"][tabindex="0"]')) continue
    const over = el.scrollWidth - el.clientWidth
    if (over <= 1) continue
    if (cs.overflowX === 'auto' || cs.overflowX === 'scroll') problems.push(`${name(el)} scrolls sideways (${over} px)`)
    else if (el.matches('input, textarea')) problems.push(`${name(el)} cuts off its text (${over} px)`)
    else if (cs.overflowX === 'visible') problems.push(`${name(el)} has content ${over} px wider than itself`)
    else if (cs.textOverflow !== 'ellipsis') problems.push(`${name(el)} cuts off content ${over} px wide`)
  }

  // No two links with the same text in one block, whatever their targets: a
  // header line with two "Learn more" (Admin → Tokens, 1.0.0-test.13). A
  // block is the link's closest paragraph, list item, table cell, heading,
  // term or description, caption, summary, legend or label, else the
  // element the link is in; so one link per row or item, the same link in
  // the sidebar and the body, or a button beside a link, is not a repeat.
  // Only links shown count, by their accessible text.
  const words = (s: string) => s.replace(/\s+/g, ' ').trim()
  // A link's name as a screen reader has it: aria-labelledby, aria-label,
  // else its content, visually hidden text and images' alt included.
  const textOf = (node: Node): string => {
    if (node.nodeType === Node.TEXT_NODE) return node.textContent ?? ''
    if (!(node instanceof Element) || node.getAttribute('aria-hidden') === 'true') return ''
    const cs = getComputedStyle(node)
    if (cs.display === 'none' || cs.visibility === 'hidden') return ''
    const label = node.getAttribute('aria-label')
    if (label?.trim()) return ` ${label} `
    if (node instanceof HTMLImageElement) return ` ${node.alt} `
    const own = [...node.childNodes].map(textOf).join('')
    return cs.display === 'inline' ? own : ` ${own} `
  }
  const accessibleText = (a: HTMLAnchorElement) => {
    const by = (a.getAttribute('aria-labelledby') ?? '').split(/\s+/).map((id) => (id && document.getElementById(id)?.textContent) || '')
    return words(by.join(' ')) || words(a.getAttribute('aria-label') ?? '') || words(textOf(a))
  }
  const BLOCK = 'p, li, td, th, dt, dd, h1, h2, h3, h4, h5, h6, caption, figcaption, summary, legend, label'
  const seen = new Map<Element, Map<string, HTMLAnchorElement>>()
  for (const a of document.querySelectorAll<HTMLAnchorElement>('a[href]')) {
    if (!shown(a)) continue
    const text = accessibleText(a)
    const block = a.closest(BLOCK) ?? a.parentElement
    if (!text || !block) continue
    const links = seen.get(block) ?? new Map<string, HTMLAnchorElement>()
    seen.set(block, links)
    const first = links.get(text)
    if (first) problems.push(`two links "${text}" in ${name(block)}: to ${first.getAttribute('href')} and to ${a.getAttribute('href')}`)
    else links.set(text, a)
  }

  // Every link from the app into a help page reads "Learn more" (the RC1
  // review, item 10), however its address was made: tools/wording.test.ts
  // reads the source, which cannot see an address held in a variable (a
  // delivery status that was itself a link). Help's pages link among
  // themselves, and the ways to Help's first page (the sidebar's Help,
  // Settings' Help row) are navigation, not a sentence's link.
  if (!location.pathname.startsWith('/help')) {
    for (const a of document.querySelectorAll<HTMLAnchorElement>('a[href]')) {
      if (!shown(a)) continue
      const u = new URL(a.href, location.href)
      if (u.origin !== location.origin || !/^\/help\/./.test(u.pathname)) continue
      const text = accessibleText(a)
      if (text !== 'Learn more') problems.push(`a link into Help reads "${text}", not "Learn more" (to ${u.pathname}${u.hash})`)
    }
  }

  // One "Learn more" for the page itself (the RC1 last pass, item 8:
  // Settings → Access tokens had the header's under its title and another
  // ending the sentence below it, to two different pages, so the check
  // above, by block, could not see them). A "Learn more" explains the part
  // of the screen it stands in: a part is a list item, a table row, a
  // dialog, details, a fieldset, a box drawn round its content, one of a
  // row of like boxes (Diagnostics' cards, each of its own as a list item
  // is), or a stretch under a heading of its own that is shown; anything
  // else is the page's own text, the title's header with it. The page's
  // own text has one "Learn more" at most, and no part has two to the same
  // place.
  if (!location.pathname.startsWith('/help')) {
    const clear = (c: string) => c === 'transparent' || /rgba\(.*,\s*0\)$/.test(c)
    const fill = (el: Element | null): string => {
      for (let a = el; a; a = a.parentElement) {
        const bg = getComputedStyle(a).backgroundColor
        if (!clear(bg)) return bg
      }
      return 'rgb(255, 255, 255)'
    }
    const drawn = (el: Element) => {
      const cs = getComputedStyle(el)
      const sides = (['Top', 'Right', 'Bottom', 'Left'] as const).filter(
        (s) => parseFloat(cs.getPropertyValue(`border-${s.toLowerCase()}-width`)) > 0 && cs.getPropertyValue(`border-${s.toLowerCase()}-style`) !== 'none' && !clear(cs.getPropertyValue(`border-${s.toLowerCase()}-color`)),
      )
      return sides.length === 4 || (!clear(cs.backgroundColor) && cs.backgroundColor !== fill(el.parentElement))
    }
    const HEADS = 'h2, h3, h4, h5, h6, legend, summary, [role="heading"]:not([aria-level="1"])'
    const kind = (el: Element) => `${el.tagName} ${el.classList[0] ?? ''}`
    const oneOfARow = (el: Element) =>
      el.matches('div[class], section[class], article[class], aside[class]') && [...(el.parentElement?.children ?? [])].filter((s) => kind(s) === kind(el) && shown(s)).length > 1
    const partOf = (a: Element): Element => {
      for (let p = a.parentElement; p && p !== document.body; p = p.parentElement) {
        if (p.matches('main, [role="main"]')) return p
        if (p.matches('li, tr, dialog, [role="dialog"], [role="alertdialog"], details, fieldset') || drawn(p) || oneOfARow(p)) return p
        const heads = [...p.querySelectorAll(HEADS)].filter((h) => shown(h) && h.compareDocumentPosition(a) & Node.DOCUMENT_POSITION_FOLLOWING)
        if (heads.length > 0) return p
      }
      return document.body
    }
    const parts = new Map<Element, HTMLAnchorElement[]>()
    for (const a of document.querySelectorAll<HTMLAnchorElement>('a[href]')) {
      if (!shown(a)) continue
      const u = new URL(a.href, location.href)
      if (u.origin !== location.origin || !/^\/help\/./.test(u.pathname)) continue
      const part = partOf(a)
      parts.set(part, [...(parts.get(part) ?? []), a])
    }
    for (const [part, links] of parts) {
      const to = links.map((l) => l.getAttribute('href') ?? '')
      if (part.matches('main, [role="main"]') || part === document.body) {
        if (links.length > 1) problems.push(`${links.length} "Learn more" in the page's own text, not in a part of their own: to ${to.join(', ')}`)
        continue
      }
      const twice = to.filter((t, i) => to.indexOf(t) !== i)
      if (twice.length > 0) problems.push(`two "Learn more" to ${twice[0]} in ${name(part)}`)
    }
  }

  // A middle dot between two things has a space on each side, outside code
  // (Overview's "up 1 minute ·database 2.2 MB", the walk-through): never
  // touching a letter or digit. A quoted one, ("· 7 items"), is Help
  // quoting what the app shows.
  const texts = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT)
  for (let n = texts.nextNode(); n; n = texts.nextNode()) {
    const parent = n.parentElement
    if (!parent || parent.closest('pre, code, kbd, samp, textarea, script, style, .mono') || !shown(parent)) continue
    const m = /[\p{L}\p{N}]·|·[\p{L}\p{N}]/u.exec(n.textContent ?? '')
    if (m) problems.push(`a middle dot without a space beside it: "${(n.textContent ?? '').trim().slice(0, 60)}" in ${name(parent)}`)
  }

  // Code is shown as typed (RC1): no ligature in the code font, so != never reads as ≠.
  for (const el of document.querySelectorAll('body *')) {
    const cs = getComputedStyle(el)
    if (/JetBrains Mono/.test(cs.fontFamily) && cs.fontVariantLigatures !== 'none' && el.textContent?.trim() && shown(el)) {
      problems.push(`${name(el)} draws code with ligatures (font-variant-ligatures: ${cs.fontVariantLigatures})`)
      break
    }
  }

  // On a desktop, a help table's column is never narrower than a word in
  // it (RC1: the error codes stood one digit to a line). A line may still
  // break after a hyphen or slash, as in any text.
  if (opts.desktop) {
    for (const cell of document.querySelectorAll<HTMLElement>('.help-md td, .help-md th')) {
      if (!shown(cell)) continue
      const cs = getComputedStyle(cell)
      const inner = cell.clientWidth - parseFloat(cs.paddingLeft) - parseFloat(cs.paddingRight)
      const walk = document.createTreeWalker(cell, NodeFilter.SHOW_TEXT)
      let widest = 0
      let word = ''
      for (let n = walk.nextNode(); n; n = walk.nextNode()) {
        const text = n.textContent ?? ''
        // A word, or the part of one up to a hyphen or slash, where a line may break anyway.
        for (const m of text.matchAll(/[^\s/-]+[/-]*|[/-]+/g)) {
          const r = document.createRange()
          r.setStart(n, m.index)
          r.setEnd(n, m.index + m[0].length)
          // A word broken over lines has more than one box; its width is theirs together.
          const w = [...r.getClientRects()].reduce((sum, b) => sum + b.width, 0)
          if (w > widest) [widest, word] = [w, m[0]]
        }
      }
      if (widest > inner + 1) problems.push(`${name(cell)} is ${Math.round(inner)} px wide, under its word "${word.slice(0, 30)}" (${Math.round(widest)} px)`)
    }
  }

  // Every field has the app's field style, .input (RC1: a textarea without it was the browser's grey).
  for (const el of document.querySelectorAll('textarea, select, input:not([type]), input[type="text"], input[type="search"], input[type="password"], input[type="number"], input[type="url"], input[type="email"], input[type="time"]')) {
    if (shown(el) && !el.classList.contains('input')) problems.push(`${name(el)} is a field without the app's field style (.input)`)
  }

  // A field's placeholder fits in it (RC1: Help's search showed "an erro").
  const ruler = document.createElement('canvas').getContext('2d')
  for (const el of document.querySelectorAll<HTMLInputElement>('input[placeholder]')) {
    if (!ruler || el.value || !shown(el)) continue
    const cs = getComputedStyle(el)
    ruler.font = `${cs.fontStyle} ${cs.fontWeight} ${cs.fontSize} ${cs.fontFamily}`
    const room = el.clientWidth - parseFloat(cs.paddingLeft) - parseFloat(cs.paddingRight)
    const need = ruler.measureText(el.placeholder).width
    if (need > room + 1) problems.push(`${name(el)} cuts off its placeholder "${el.placeholder}" (${Math.round(need)} px in ${Math.round(room)})`)
  }

  // Text fields, textareas and selects at least 160 px wide on a desktop.
  if (opts.desktop) {
    for (const el of document.querySelectorAll<HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement>('input, textarea, select')) {
      if (el instanceof HTMLInputElement && ['checkbox', 'radio', 'range', 'color', 'file', 'hidden', 'submit', 'button', 'reset', 'image'].includes(el.type)) continue
      if (!shown(el)) continue
      const w = el.getBoundingClientRect().width
      if (w < 160) problems.push(`${name(el)} is ${Math.round(w)} px wide, under 160`)
    }
  }

  // The body starts at the title's left edge and keeps the header's right
  // margin. Bands that run the main column's full width (a row's divider)
  // are part of the frame; what is in them is not.
  const title = document.querySelector('main h1') ?? document.querySelector('h1')
  // A page with a column of its own beside the text (Help) is measured in its article.
  const frame = title?.closest('article') ?? title?.closest('main') ?? document.body
  if (title && shown(title)) {
    // The title's header, or (a sign-in page's lead column) the title alone.
    const head = title.closest('header') ?? title
    const t = document.createRange()
    t.selectNodeContents(title)
    const titleLeft = Math.min(...[...t.getClientRects()].map((r) => r.left))
    const hb = head.getBoundingClientRect()
    const hs = getComputedStyle(head)
    const rightEdge = head.tagName === 'HEADER' ? hb.right - parseFloat(hs.paddingRight) : Infinity
    const fb = frame.getBoundingClientRect()
    let left = Infinity
    let right = -Infinity
    let leftAt = ''
    let rightAt = ''
    const take = (r: DOMRect, what: () => string, band = { left: false, right: false }) => {
      if (r.width < 1 || r.height < 1) return
      if (r.left <= fb.left + 1 && r.right >= fb.right - 1) return
      // A divider or tint from either of the column's edges, without a side
      // of its own there (a row of cards: what is in them is still measured).
      if (band.left && r.left <= fb.left + 1) return
      if (band.right && r.right >= fb.right - 1) return
      if (r.left < left) {
        left = r.left
        leftAt = what()
      }
      if (r.right > right) {
        right = r.right
        rightAt = what()
      }
    }
    const inBody = (el: Element) => frame.contains(el) && !head.contains(el) && !el.closest('[role="dialog"], [role="alertdialog"], .skip-link, .update-prompt')
    const edged = (cs: CSSStyleDeclaration) => {
      const side = (w: string, s: string, c: string) => parseFloat(w) > 0 && s !== 'none' && !/rgba\(.*,\s*0\)$|transparent/.test(c)
      return (
        side(cs.borderLeftWidth, cs.borderLeftStyle, cs.borderLeftColor) ||
        side(cs.borderTopWidth, cs.borderTopStyle, cs.borderTopColor) ||
        side(cs.borderBottomWidth, cs.borderBottomStyle, cs.borderBottomColor) ||
        !/rgba\(.*,\s*0\)$|transparent/.test(cs.backgroundColor)
      )
    }
    for (const el of frame.querySelectorAll('*')) {
      if (!inBody(el) || !shown(el)) continue
      const cs = getComputedStyle(el)
      if (cs.position === 'fixed') continue
      // A button without a border or fill of its own (a row's hit area) is its text.
      const control = el.matches('input, textarea, select, img, svg, video, canvas')
      const side = (w: string, st: string, c: string) => parseFloat(w) > 0 && st !== 'none' && !/rgba\(.*,\s*0\)$|transparent/.test(c)
      const leftSide = side(cs.borderLeftWidth, cs.borderLeftStyle, cs.borderLeftColor)
      const rightSide = side(cs.borderRightWidth, cs.borderRightStyle, cs.borderRightColor)
      if (control || edged(cs)) take(el.getBoundingClientRect(), () => name(el), { left: !control && !leftSide, right: !control && !rightSide })
    }
    const walk = document.createTreeWalker(frame, NodeFilter.SHOW_TEXT)
    for (let n = walk.nextNode(); n; n = walk.nextNode()) {
      const parent = n.parentElement
      if (!parent || !n.textContent?.trim() || !inBody(parent) || !shown(parent) || getComputedStyle(parent).position === 'fixed') continue
      if (parent.closest('svg, select, option')) continue
      // Text in a box that clips or scrolls it is measured by that box.
      let clip: Element | null = null
      for (let a: Element | null = parent; a && a !== frame; a = a.parentElement) {
        if (getComputedStyle(a).overflowX !== 'visible') clip = a
      }
      if (clip) {
        const c = clip
        take(c.getBoundingClientRect(), () => name(c))
        continue
      }
      const r = document.createRange()
      r.selectNodeContents(n)
      for (const box of r.getClientRects()) take(box, () => `the text "${n.textContent?.trim().slice(0, 30)}" in ${name(parent)}`)
    }
    if (left !== Infinity && Math.abs(left - titleLeft) > 1) {
      problems.push(`the body starts at ${Math.round(left - fb.left)} px, the title at ${Math.round(titleLeft - fb.left)} px (${leftAt})`)
    }
    if (right > rightEdge + 1) problems.push(`the body runs ${Math.round(right - rightEdge)} px past the header's right margin (${rightAt})`)
  }
  return problems
}

/**
 * The sidebar's rows (docs/specs/T1a-ui.md, section 3): every row the same
 * height with its text at the same indent; the current row's highlight the
 * same box as any other row's; the group gaps equal.
 */
export function sidebarProblems(): string[] {
  const problems: string[] = []
  for (const nav of document.querySelectorAll('nav.sidebar, nav.admin-nav')) {
    if (nav.getBoundingClientRect().width === 0) continue
    const rows = [...nav.querySelectorAll<HTMLElement>('.nav-link, .nav-topic')].filter((r) => r.getBoundingClientRect().height > 0)
    const textLeft = (el: Element) => {
      const walk = document.createTreeWalker(el, NodeFilter.SHOW_TEXT)
      for (let n = walk.nextNode(); n; n = walk.nextNode()) {
        if (!n.textContent?.trim()) continue
        const r = document.createRange()
        r.selectNodeContents(n)
        return r.getBoundingClientRect().left - el.getBoundingClientRect().left
      }
      return NaN
    }
    const line = (r: HTMLElement) => {
      const b = r.getBoundingClientRect()
      return { text: r.innerText.trim().split('\n')[0], height: Math.round(b.height), indent: Math.round(textLeft(r) + b.left - nav.getBoundingClientRect().left), left: Math.round(b.left), right: Math.round(b.right) }
    }
    const lines = rows.map(line)
    const first = lines[0]
    if (!first) continue
    for (const l of lines) {
      if (l.height !== first.height) problems.push(`sidebar row "${l.text}" is ${l.height} px high, "${first.text}" ${first.height} px`)
      if (Math.abs(l.indent - first.indent) > 1) problems.push(`sidebar row "${l.text}" has its text at ${l.indent} px, "${first.text}" at ${first.indent} px`)
      if (l.left !== first.left || l.right !== first.right) problems.push(`sidebar row "${l.text}" spans ${l.left}–${l.right} px, "${first.text}" ${first.left}–${first.right} px`)
    }
    for (const h of nav.querySelectorAll('.nav-heading, .sidebar-search .field-label')) {
      const i = Math.round(textLeft(h) + h.getBoundingClientRect().left - nav.getBoundingClientRect().left)
      if (Math.abs(i - first.indent) > 1) problems.push(`"${(h as HTMLElement).innerText.trim().split('\n')[0]}" has its text at ${i} px, the rows at ${first.indent} px`)
    }
    const groups = [...nav.querySelectorAll('.nav-group')].map((g) => g.getBoundingClientRect())
    const gaps = groups.slice(1).map((g, i) => Math.round(g.top - groups[i].bottom))
    if (new Set(gaps).size > 1) problems.push(`the gaps between the sidebar's groups differ: ${gaps.join(', ')} px`)
  }
  return problems
}
