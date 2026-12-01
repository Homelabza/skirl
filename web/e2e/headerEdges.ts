// SPDX-License-Identifier: AGPL-3.0-only

// Nothing drawn in a page's header runs past its content's edges, run in the
// page by layout.spec.ts on every route: a border, an underline or a fill
// stays between the header's left and right padding. On a phone a topic's
// tabs were pulled 8 px out on each side, so the chosen tab's underline ran
// past the edge the title and the body keep.

export function headerEdgeProblems(): string[] {
  const problems: string[] = []
  const clear = (c: string) => c === 'transparent' || /rgba\(.*,\s*0\)$/.test(c)
  for (const head of document.querySelectorAll<HTMLElement>('header.page-header')) {
    const hb = head.getBoundingClientRect()
    if (hb.width === 0) continue
    const hs = getComputedStyle(head)
    const left = hb.left + parseFloat(hs.paddingLeft)
    const right = hb.right - parseFloat(hs.paddingRight)
    for (const el of head.querySelectorAll<HTMLElement>('*')) {
      const cs = getComputedStyle(el)
      const r = el.getBoundingClientRect()
      if (r.width === 0 || r.height === 0 || cs.visibility === 'hidden' || cs.display === 'none') continue
      const sides = (['top', 'right', 'bottom', 'left'] as const).filter(
        (s) => parseFloat(cs.getPropertyValue(`border-${s}-width`)) > 0 && cs.getPropertyValue(`border-${s}-style`) !== 'none' && !clear(cs.getPropertyValue(`border-${s}-color`)),
      )
      if (sides.length === 0 && clear(cs.backgroundColor)) continue
      const what = `<${el.tagName.toLowerCase()}${el.className ? `.${String(el.className).trim().split(/\s+/).join('.')}` : ''}> "${el.innerText.trim().split('\n')[0].slice(0, 30)}"`
      if (r.left < left - 1) problems.push(`${what} is drawn ${Math.round(left - r.left)} px past the header's left edge`)
      if (r.right > right + 1) problems.push(`${what} is drawn ${Math.round(r.right - right)} px past the header's right edge`)
    }
  }
  return problems
}
