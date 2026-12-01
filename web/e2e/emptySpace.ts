// SPDX-License-Identifier: AGPL-3.0-only

// A box much taller than what it holds, run in the page by layout.spec.ts
// on every route. Connect's "Set up curl" card had about 190 px of nothing
// in it: the Send tab's setup kept its flex-basis, a width beside "Latest
// here" on a topic's page, inside Connect's column, where it became a
// height. Found two ways:
// - an item of a column of flex items whose flex-basis is a length, taller
//   than its content by more than LIMIT px: the basis made it a height;
// - a box drawn round its content (a border all round, or a fill of its
//   own) more than LIMIT px taller than its content. A table's cells, and
//   boxes a row or grid stretches to their neighbours' height, are left out.
// Content is the boxes and text inside, down to the last; the box's own
// padding and border are not counted as empty.

export function emptySpaceProblems(): string[] {
  const LIMIT = 40
  const problems: string[] = []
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
    const sides = ['top', 'right', 'bottom', 'left'].filter(
      (s) => parseFloat(cs.getPropertyValue(`border-${s}-width`)) > 0 && cs.getPropertyValue(`border-${s}-style`) !== 'none' && !clear(cs.getPropertyValue(`border-${s}-color`)),
    )
    return sides.length === 4 || (!clear(cs.backgroundColor) && cs.backgroundColor !== fill(el.parentElement))
  }
  const shown = (el: Element) => {
    const r = el.getBoundingClientRect()
    const cs = getComputedStyle(el)
    return r.width > 0 && r.height > 0 && cs.visibility !== 'hidden' && cs.display !== 'none'
  }
  const name = (el: Element) => {
    const cls = typeof el.className === 'string' && el.className.trim() ? `.${el.className.trim().split(/\s+/).join('.')}` : ''
    return `<${el.tagName.toLowerCase()}${cls}> "${((el as HTMLElement).innerText ?? '').trim().split('\n')[0].slice(0, 40)}"`
  }
  const SOLID = 'button, input, textarea, select, img, svg, pre, video, canvas, iframe'
  /** How far down el's content reaches: its boxes and text, out of flow left out. */
  const contentBottom = (el: Element) => {
    const cs = getComputedStyle(el)
    let bottom = el.getBoundingClientRect().top + parseFloat(cs.borderTopWidth) + parseFloat(cs.paddingTop)
    const walk = document.createTreeWalker(el, NodeFilter.SHOW_ELEMENT | NodeFilter.SHOW_TEXT)
    for (let n = walk.nextNode(); n; n = walk.nextNode()) {
      if (n.nodeType === Node.TEXT_NODE) {
        if (!n.textContent?.trim()) continue
        const r = document.createRange()
        r.selectNodeContents(n)
        const b = r.getBoundingClientRect()
        if (b.height > 0) bottom = Math.max(bottom, b.bottom)
        continue
      }
      const child = n as Element
      const ccs = getComputedStyle(child)
      if (['fixed', 'absolute'].includes(ccs.position) || ccs.display === 'none' || ccs.visibility === 'hidden') continue
      const b = child.getBoundingClientRect()
      if (b.width > 0 && b.height > 0 && (child.matches(SOLID) || drawn(child))) bottom = Math.max(bottom, b.bottom)
    }
    return bottom
  }
  for (const el of document.querySelectorAll('body *')) {
    if (!(el instanceof HTMLElement) || !shown(el) || el.matches(`${SOLID}, a, nav, nav *, table, table *`)) continue
    const cs = getComputedStyle(el)
    if (['fixed', 'absolute'].includes(cs.position)) continue
    const parent = getComputedStyle(el.parentElement as Element)
    const column = parent.display.includes('flex') && parent.flexDirection.startsWith('column')
    const basis = column && /^\d+(\.\d+)?px$/.test(cs.flexBasis) && parseFloat(cs.flexBasis) > 0
    const stretched = (parent.display.includes('flex') && parent.flexDirection.startsWith('row')) || parent.display.includes('grid')
    if (!basis && (stretched || !drawn(el))) continue
    const r = el.getBoundingClientRect()
    const empty = r.bottom - parseFloat(cs.borderBottomWidth) - parseFloat(cs.paddingBottom) - contentBottom(el)
    if (empty > LIMIT) {
      problems.push(
        basis
          ? `${name(el)} is ${Math.round(empty)} px taller than its content: its flex-basis (${cs.flexBasis}) is a height in its column`
          : `${name(el)} is ${Math.round(empty)} px taller than its content`,
      )
    }
  }
  return problems
}
