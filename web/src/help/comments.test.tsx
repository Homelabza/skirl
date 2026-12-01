// SPDX-License-Identifier: AGPL-3.0-only

import { renderToStaticMarkup } from 'react-dom/server'
import { MemoryRouter } from 'react-router'
import { describe, expect, it } from 'vitest'
import { withoutComments } from './comments.ts'
import { HelpMarkdown } from './HelpMarkdown.tsx'
import { sectionsOf } from './search.ts'

// Help's HTML comments are left out of a page and of its search (SEC4,
// js/incomplete-multi-character-sanitization): every one, including one
// that taking another out makes. One pass left "<!-- b -->" of
// "<!-<!-- a -->- b -->".
const PAGE = `# Privacy

Before <!-<!-- a -->- b --> after.

<!-<!-- marker -->- test -->
Last line.
`

describe('Help without its comments', () => {
  it('takes out a comment that taking out another one makes', () => {
    expect(withoutComments('x <!-<!-- a -->- b --> y')).toBe('x  y')
    expect(withoutComments('<!-<!-- a -->- b -->\nnext', { lineEnd: true })).toBe('next')
    expect(withoutComments('no comment here')).toBe('no comment here')
  })

  it('search reads no comment', () => {
    const lines = sectionsOf('privacy', 'Privacy', PAGE).flatMap((s) => s.lines.map((l) => l.text))
    expect(lines.join('\n')).not.toMatch(/<!--|-->/)
    expect(lines).toContain('Before  after.')
  })

  it('a page shows no comment', () => {
    const html = renderToStaticMarkup(
      <MemoryRouter>
        <HelpMarkdown page="privacy" text={PAGE} />
      </MemoryRouter>,
    )
    expect(html).not.toMatch(/&lt;!--|<!--|--&gt;/)
    expect(html).toContain('Last line.')
  })
})
