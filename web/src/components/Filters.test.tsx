// SPDX-License-Identifier: AGPL-3.0-only

import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'
import { Filters } from './Filters.tsx'

// The "Scheduled" filter: offered to those who may send to the topic only.
describe('Filters', () => {
  const html = (scheduled: boolean, value: 'all' | 'scheduled' = 'all') =>
    renderToStaticMarkup(<Filters value={value} onChange={() => undefined} onMarkAllRead={() => undefined} markAllDisabled={false} scheduled={scheduled} />)

  it('offers Scheduled only to those who may send', () => {
    expect(html(true)).toContain('>Scheduled</button>')
    expect(html(false)).not.toContain('Scheduled')
  })

  it('shows it pressed when chosen', () => {
    expect(html(true, 'scheduled')).toMatch(/aria-pressed="true"[^>]*>Scheduled</)
  })
})
