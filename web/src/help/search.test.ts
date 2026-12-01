// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from 'vitest'
import { cellsOf, excerpt, marks, plain, queryWords, searchHelp, sectionsOf } from './search.ts'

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

## server restarted

Too late to be worth sending.

## Codes

| Code | Answer |
|---|---|
| 40101 | **Wrong username or password.** Check the token. |
`

describe('help search', () => {
  const sections = sectionsOf('your-settings', 'Your settings', PAGE)

  it('cuts a page into sections with GitHub’s anchors', () => {
    expect(sections.map((s) => [s.heading, s.anchor])).toEqual([
      ['Your settings', ''],
      ['Quiet hours', 'quiet-hours'],
      ['Quiet hours', 'quiet-hours-1'],
      ['server restarted', 'server-restarted'],
      ['Codes', 'codes'],
    ])
    expect(sections[1].lines).toEqual([
      { text: 'Settings → Quiet hours sets times with no notifications.', kind: 'prose' },
      { text: 'curl -d "hi" https://notify.example.com/backups', kind: 'code' },
      { text: 'Setting · Default', kind: 'row', cells: ['Setting', 'Default'], head: true },
      { text: 'Keep messages (days) · 30', kind: 'row', cells: ['Keep messages (days)', '30'], head: false },
    ])
  })

  it('reads Markdown as it reads', () => {
    expect(plain('- **New token** makes [a token](tokens.md#x), `tk_x`')).toBe('New token makes a token, tk_x')
    expect(plain('|---|---|')).toBe('')
    expect(plain('> Priority 4 · Tags: warning')).toBe('Priority 4 · Tags: warning')
    expect(cellsOf('| `40101` | **Wrong.** See [Tokens](tokens.md). |')).toEqual(['40101', 'Wrong. See Tokens.'])
    expect(cellsOf('|---|:---:|')).toEqual([])
  })

  it('finds a section by words that start words in it, the heading first', () => {
    expect(searchHelp(sections, 'quiet hour')[0]).toMatchObject({ anchor: 'quiet-hours', heading: 'Quiet hours' })
    expect(searchHelp(sections, 'Keep messages (days)')[0]).toMatchObject({ anchor: 'quiet-hours' })
    expect(searchHelp(sections, 'notify.example.com')[0]).toMatchObject({ anchor: 'quiet-hours' })
    expect(searchHelp(sections, 'yourself')[0]).toMatchObject({ anchor: '', heading: 'Your settings' })
    expect(searchHelp(sections, 'zzz')).toEqual([])
    expect(searchHelp(sections, '   ')).toEqual([])
  })

  // P1: "restart" showed "restart: unless-stopped" and a table row's cells
  // run together, and "server restarted" (in its heading only) showed nothing.
  it('shows words, never code or a row run together', () => {
    // Found in code: the section's first sentence.
    expect(searchHelp(sections, 'notify.example.com')[0]?.line).toBe('Settings → Quiet hours sets times with no notifications.')
    // Found in a table: the one cell.
    expect(searchHelp(sections, 'Keep messages (days)')[0]?.line).toBe('Keep messages (days)')
    expect(searchHelp(sections, 'token')[0]).toMatchObject({ anchor: 'codes', line: 'Wrong username or password. Check the token.' })
    // Found in the heading alone: its first sentence.
    expect(searchHelp(sections, 'restart')[0]).toMatchObject({ heading: 'server restarted', line: 'Too late to be worth sending.' })
    // Found in the header alone: the first row's widest cell, never the header.
    expect(searchHelp(sections, 'answer')[0]).toMatchObject({ anchor: 'codes', line: 'Wrong username or password. Check the token.' })
  })

  it('prefers a sentence to a cell that holds as many of the words', () => {
    const lines = sectionsOf('your-settings', 'T', '# T\n\n| A | B |\n|---|---|\n| quiet | x |\n\nQuiet hours, in a sentence.\n')[0].lines
    expect(excerpt(lines, queryWords('quiet'))).toBe('Quiet hours, in a sentence.')
    expect(excerpt(lines, queryWords('x'))).toBe('x')
    expect(excerpt([{ text: 'echo hi', kind: 'code' }], queryWords('hi'))).toBe('')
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
