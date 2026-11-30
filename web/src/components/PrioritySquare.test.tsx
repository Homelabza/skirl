// SPDX-License-Identifier: AGPL-3.0-only

import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'
import { PrioritySquare } from './PrioritySquare.tsx'

describe('PrioritySquare', () => {
  it.each([
    [1, 'Priority 1 Min'],
    [2, 'Priority 2 Low'],
    [3, 'Priority 3 Default'],
    [4, 'Priority 4 High'],
    [5, 'Priority 5 Urgent'],
  ])('shows %i with its number and name', (p, label) => {
    const html = renderToStaticMarkup(<PrioritySquare priority={p} />)
    expect(html).toBe(`<span class="prio prio-${p}" role="img" aria-label="${label}" title="${label}">${p}</span>`)
  })

  it('treats a missing or odd priority as 3', () => {
    for (const p of [undefined, 0, 9, -1]) {
      expect(renderToStaticMarkup(<PrioritySquare priority={p} />)).toContain('class="prio prio-3"')
    }
  })
})
