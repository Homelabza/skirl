// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from 'vitest'
import { marks, plain, queryWords, searchHelp, sectionsOf } from './search.ts'

const PAGE = `# Your settings

What you can change for yourself.

## Quiet hours

**Settings → Quiet hours** sets times with no notifications.

<!-- test -->
\`\`\`sh
curl -d "hi" https://notify.example.com/backups
\`\`\`

| Setting | Default |
|---|---|
| Keep messages (days) | 30 |

## Quiet hours

A second heading of the same name.
`

describe('help search', () => {
  const sections = sectionsOf('your-settings', 'Your settings', PAGE)

  it('cuts a page into sections with GitHub’s anchors', () => {
    expect(sections.map((s) => [s.heading, s.anchor])).toEqual([
      ['Your settings', ''],
      ['Quiet hours', 'quiet-hours'],
      ['Quiet hours', 'quiet-hours-1'],
    ])
    expect(sections[1].lines).toEqual([
      'Settings → Quiet hours sets times with no notifications.',
      'curl -d "hi" https://notify.example.com/backups',
      'Setting · Default',
      'Keep messages (days) · 30',
    ])
  })

  it('reads Markdown as it reads', () => {
    expect(plain('- **New token** makes [a token](tokens.md#x), `tk_x`')).toBe('New token makes a token, tk_x')
    expect(plain('|---|---|')).toBe('')
    expect(plain('> Priority 4 · Tags: warning')).toBe('Priority 4 · Tags: warning')
  })

  it('finds a section by words that start words in it, the heading first', () => {
    expect(searchHelp(sections, 'quiet hour')[0]).toMatchObject({ anchor: 'quiet-hours', heading: 'Quiet hours' })
    expect(searchHelp(sections, 'Keep messages (days)')[0]).toMatchObject({ anchor: 'quiet-hours', line: 'Keep messages (days) · 30' })
    expect(searchHelp(sections, 'notify.example.com')[0]?.line).toContain('curl')
    expect(searchHelp(sections, 'yourself')[0]).toMatchObject({ anchor: '', heading: 'Your settings' })
    expect(searchHelp(sections, 'zzz')).toEqual([])
    expect(searchHelp(sections, '   ')).toEqual([])
  })

  it('needs every word somewhere in the section', () => {
    expect(searchHelp(sections, 'quiet second').map((r) => r.anchor)).toEqual(['quiet-hours-1'])
  })

  it('marks what matched', () => {
    expect(marks('Rate limits explained', queryWords('rate limit'))).toEqual([
      { text: 'Rate', mark: true },
      { text: ' ', mark: false },
      { text: 'limit', mark: true },
      { text: 's explained', mark: false },
    ])
    expect(marks('pve-01 is down', queryWords('pve-01'))).toEqual([
      { text: 'pve-01', mark: true },
      { text: ' is down', mark: false },
    ])
  })
})
