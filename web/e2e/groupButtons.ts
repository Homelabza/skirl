// SPDX-License-Identifier: AGPL-3.0-only

// The buttons of one group of controls (role="group") are drawn alike: all
// with a border, or all without. Run in the page by layout.spec.ts on every
// route. "Mark all read" was grey text beside the bordered filter chips.

export function groupButtonProblems(): string[] {
  const problems: string[] = []
  const clear = (c: string) => c === 'transparent' || /rgba\(.*,\s*0\)$/.test(c)
  const bordered = (b: Element) => {
    const cs = getComputedStyle(b)
    return parseFloat(cs.borderTopWidth) > 0 && cs.borderTopStyle !== 'none' && !clear(cs.borderTopColor)
  }
  for (const group of document.querySelectorAll('[role="group"]')) {
    const buttons = [...group.querySelectorAll<HTMLElement>('button')].filter((b) => b.getBoundingClientRect().width > 0 && getComputedStyle(b).visibility !== 'hidden')
    const plain = buttons.filter((b) => !bordered(b))
    if (plain.length > 0 && plain.length < buttons.length) {
      const label = group.getAttribute('aria-label') ?? ''
      problems.push(`in the group "${label}", ${plain.map((b) => `"${b.innerText.trim()}"`).join(', ')} without a border beside bordered buttons`)
    }
  }
  return problems
}
