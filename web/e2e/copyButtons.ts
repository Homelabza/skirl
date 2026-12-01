// SPDX-License-Identifier: AGPL-3.0-only

// Every Copy drawn one way, as a code box draws it (docs/specs/P1.md,
// section 1: Copy was outlined in code boxes, plain text in a sender's
// values, primary for "Copy install link"): run in the page by
// layout.spec.ts on every route. A button that reads Copy, Copied or
// "Copy …" must look as a Copy drawn in a code box's head does at this width
// and theme, which it draws for the purpose; and in a row of a sender's
// values it stands beside the value, not under it. A sender's own buttons
// on a message (.row-actions) and a menu's items are not Skirl's Copy.
// tools/copyBoxes.test.ts holds the source to the same.

export function copyButtonProblems(): string[] {
  const problems: string[] = []
  const shown = (el: Element) => {
    const r = el.getBoundingClientRect()
    const cs = getComputedStyle(el)
    return r.width > 0 && r.height > 0 && cs.visibility !== 'hidden' && cs.display !== 'none'
  }
  const copies = [...document.querySelectorAll<HTMLElement>('button, a.btn, [role="button"]')].filter(
    (b) => shown(b) && /^(Copy|Copied)\b/.test(b.innerText.trim()) && !b.closest('.row-actions, [role="menu"]'),
  )
  if (copies.length === 0) return problems

  // A code box's Copy, drawn out of sight in the page's column: what every Copy looks like here.
  const make = <K extends keyof HTMLElementTagNameMap>(tag: K, cls: string, text = '') => Object.assign(document.createElement(tag), { className: cls, textContent: text })
  const box = make('div', 'code-block')
  box.style.cssText = 'position: absolute; visibility: hidden; left: 0; top: 0'
  const head = make('div', 'code-head')
  const button = make('button', 'btn btn-outline btn-small', 'Copy')
  head.append(make('span', 'mono dim', 'sh'), button)
  box.append(head)
  ;(document.querySelector('main') ?? document.body).append(box)
  const PROPS = [
    'height',
    'padding-left',
    'padding-right',
    'border-top-width',
    'border-top-style',
    'border-top-color',
    'border-right-color',
    'border-bottom-color',
    'border-left-color',
    'border-radius',
    'background-color',
    'color',
    'font-family',
    'font-size',
    'font-weight',
  ]
  const ref = getComputedStyle(button)
  const want = Object.fromEntries(PROPS.map((p) => [p, ref.getPropertyValue(p)]))
  box.remove()

  for (const b of copies) {
    const cs = getComputedStyle(b)
    const differ = PROPS.filter((p) => cs.getPropertyValue(p) !== want[p])
    if (differ.length > 0) {
      problems.push(`"${b.innerText.trim()}" (.${b.className.split(/\s+/).join('.')}) is not drawn as a code box's Copy: ${differ.map((p) => `${p} ${cs.getPropertyValue(p)}, not ${want[p]}`).join('; ')}`)
    }
    // In a row of values, beside the value it copies: never pushed under it.
    const row = b.closest('.send-field dd')
    const value = row && [...row.children].find((c) => c !== b && shown(c))
    if (value) {
      const v = value.getBoundingClientRect()
      const c = b.getBoundingClientRect()
      if (c.left < v.right - 1 || c.top >= v.bottom - 1) problems.push(`"${b.innerText.trim()}" stands under its value "${(value as HTMLElement).innerText.trim().slice(0, 40)}", not beside it`)
    }
  }
  return problems
}
