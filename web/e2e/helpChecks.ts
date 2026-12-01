// SPDX-License-Identifier: AGPL-3.0-only

// A help page's tables, "It prints" boxes and headings, measured in the page
// (page.evaluate): self-contained, it returns what is wrong in words, or
// nothing. docs/specs/P1.md, section 1, decision 6: words do not break
// inside themselves; a table too wide for the screen scrolls sideways inside
// its own box, which the keyboard reaches; error codes and option names
// stay whole.

/**
 * A word broken over two lines in a table cell (a line may still break
 * after a hyphen, a slash or a question mark, as in any text or address,
 * but not inside a name in code: "--base-url" stays whole) or in an "It
 * prints" box (only at a space); a table wider than its box that does not
 * scroll inside a box of its own that is named and reached from the
 * keyboard, or that scrolls on a desktop at all; a heading with a straight
 * double quote; and a heading's "#" that is not just after its last word.
 */
export function helpProblems(opts: { desktop: boolean }): string[] {
  const problems: string[] = []
  const shown = (el: Element) => {
    const r = el.getBoundingClientRect()
    return (r.width > 0 || r.height > 0) && getComputedStyle(el).visibility !== 'hidden'
  }
  const where = (el: Element) => {
    const cell = el.closest('td, th')
    const row = cell?.closest('tr')
    const first = row?.querySelector('td, th')?.textContent?.trim().slice(0, 30)
    return cell ? `a cell of the row "${first}"` : 'an "It prints" box'
  }
  // The boxes of a range on more than one line: two that share no height.
  const lines = (r: Range) => {
    const boxes = [...r.getClientRects()].filter((b) => b.width > 0 && b.height > 0)
    const out: DOMRect[] = []
    for (const b of boxes) if (!out.some((o) => b.top < o.bottom - 2 && o.top < b.bottom - 2)) out.push(b)
    return out.length
  }

  for (const box of document.querySelectorAll<HTMLElement>('.help-md td, .help-md th, .help-md .code-output pre')) {
    if (!shown(box)) continue
    const walk = document.createTreeWalker(box, NodeFilter.SHOW_TEXT)
    for (let n = walk.nextNode(); n; n = walk.nextNode()) {
      const text = n.textContent ?? ''
      // In a cell, a word, or the part of one up to a hyphen, slash or
      // question mark, where a line may break anyway, a flag's leading "--"
      // with it; in what a command prints, all that is between two spaces.
      for (const m of text.matchAll(box.matches('pre') ? /\S+/g : /-*[^\s/?-]+[/?-]*/g)) {
        const r = document.createRange()
        r.setStart(n, m.index)
        r.setEnd(n, m.index + m[0].length)
        const k = lines(r)
        if (k > 1) problems.push(`"${m[0].slice(0, 40)}" is broken over ${k} lines in ${where(box)}`)
      }
    }
  }
  // A name in a table (code without a space: an option, a variable, a path) is on one line;
  // so is each name of a list (127.0.0.0/8,::1/128), which may break only after a comma.
  for (const code of document.querySelectorAll<HTMLElement>('.help-md td code, .help-md th code')) {
    const text = code.textContent ?? ''
    if (/\s/.test(text) || !shown(code)) continue
    if (/,./.test(text) && !code.classList.contains('code-list')) problems.push(`the list "${text.slice(0, 40)}" is not marked as one in ${where(code)}`)
    const names = code.classList.contains('code-list') ? [...code.querySelectorAll<HTMLElement>('.code-name')] : [code]
    for (const n of names) {
      const r = document.createRange()
      r.selectNodeContents(n)
      const k = lines(r)
      if (k > 1) problems.push(`the name "${(n.textContent ?? '').slice(0, 40)}" is broken over ${k} lines in ${where(code)}`)
    }
  }

  // A table wider than its box scrolls in a box of its own: a region named
  // for the reader, which the keyboard reaches (tabindex 0) and so scrolls.
  for (const table of document.querySelectorAll<HTMLElement>('.help-md table')) {
    if (!shown(table)) continue
    const box = table.parentElement
    const first = table.querySelector('th, td')?.textContent?.trim().slice(0, 30)
    if (!box?.classList.contains('help-table')) {
      problems.push(`the table "${first}" is not in a box of its own (.help-table)`)
      continue
    }
    const over = box.scrollWidth - box.clientWidth
    if (over <= 1) continue
    if (opts.desktop) problems.push(`the table "${first}" scrolls sideways on a desktop (${over} px)`)
    const cs = getComputedStyle(box)
    if (cs.overflowX !== 'auto' && cs.overflowX !== 'scroll') problems.push(`the table "${first}" is ${over} px wider than its box, which does not scroll`)
    if (box.tabIndex !== 0) problems.push(`the table "${first}" scrolls in a box the keyboard does not reach (tabindex ${box.getAttribute('tabindex')})`)
    const by = (box.getAttribute('aria-labelledby') ?? '').split(/\s+/).map((id) => (id && document.getElementById(id)?.textContent?.trim()) || '')
    const label = by.join(' ').trim() || box.getAttribute('aria-label')?.trim()
    if (box.getAttribute('role') !== 'region' || !label) problems.push(`the table "${first}" scrolls in a box without a role and a name (role ${box.getAttribute('role')}, name "${label ?? ''}")`)
  }

  // A heading has no straight double quote outside code: the heading font
  // draws one as a closing quote, so 'How "received" is confirmed' read
  // 'How ”received” is confirmed'. Typographic quotes keep the anchor.
  for (const h of document.querySelectorAll('.help-md :is(h1, h2, h3, h4)')) {
    const walk = document.createTreeWalker(h, NodeFilter.SHOW_TEXT)
    for (let n = walk.nextNode(); n; n = walk.nextNode()) {
      if (n.textContent?.includes('"') && !n.parentElement?.closest('code')) problems.push(`the heading "${h.textContent?.trim().slice(0, 40)}" has a straight double quote`)
    }
  }

  // A heading's "#" stands just after its last word, on the same line, also
  // when the heading wraps (it stood at the right edge of the column).
  for (const link of document.querySelectorAll<HTMLElement>('.help-md .heading-link')) {
    const heading = link.parentElement?.querySelector('h1, h2, h3, h4')
    if (!heading || !shown(link)) continue
    const r = document.createRange()
    r.selectNodeContents(heading)
    const boxes = [...r.getClientRects()].filter((b) => b.width > 0 && b.height > 0)
    const last = boxes.reduce((a, b) => (b.bottom > a.bottom + 2 || (Math.abs(b.bottom - a.bottom) <= 2 && b.right > a.right) ? b : a), boxes[0])
    const l = [...link.getClientRects()][0]
    if (!last || !l) continue
    const sameLine = l.top < last.bottom && last.top < l.bottom
    const gap = l.left - last.right
    if (!sameLine || gap < 0 || gap > 16) {
      problems.push(`the "#" of the heading "${heading.textContent?.trim().slice(0, 40)}" is ${sameLine ? `${Math.round(gap)} px after` : 'not on the line of'} its last word`)
    }
  }
  return problems
}
