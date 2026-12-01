// SPDX-License-Identifier: AGPL-3.0-only

// docs/specs/T2.md, section 5: Help's search, over the real pages, finds
// "quiet hours", "rate limit", "Wazuh", "restart", an admin setting by its
// label and an error by its text, among its first results. e2e/help.spec.ts
// does the same in the browser.

import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { describe, expect, it } from 'vitest'
import { HELP_CONTENTS } from '../src/help/contents.ts'
import { searchHelp, sectionsOf } from '../src/help/search.ts'

const HELP = new URL('../../docs/help', import.meta.url).pathname
const sections = HELP_CONTENTS.flatMap((p) => sectionsOf(p.id, p.title, readFileSync(join(HELP, `${p.id}.md`), 'utf8')))

/** The first five results, as page#anchor. */
const top = (q: string) =>
  searchHelp(sections, q)
    .slice(0, 5)
    .map((r) => `${r.page}#${r.anchor}`)

describe('help search over the real pages', () => {
  it.each([
    ['quiet hours', /#quiet-hours$/],
    ['rate limit', /^rate-limits#/],
    ['Wazuh', /^wazuh#/],
    ['restart', /^docker#/],
    ['Keep messages (days)', /^admin-settings#keep-messages-days$/],
    ['Wrong username or password', /^errors#/],
    ['Notify me from priority', /^(topics|phones|your-settings)#/],
    ['Not receiving', /^(delivery|phones|your-settings|troubleshooting)#/],
  ])('%s', (q, want) => {
    const found = top(q)
    expect(found.some((r) => want.test(r)), `${q}: ${found.join(' ')}`).toBe(true)
  })

  // P1, /help?q=restart: excerpts quoted "restart: unless-stopped", a curl
  // -H line and table rows run together, and "server restarted" had none.
  it.each(['restart', 'rate limit', 'token', 'Wazuh', 'backup', 'proxy', 'priority'])('%s: every excerpt is a sentence or one cell, never code', (q) => {
    for (const r of searchHelp(sections, q)) {
      const s = sections.find((x) => x.page === r.page && x.anchor === r.anchor)
      const words = s?.lines.flatMap((l) => (l.kind === 'prose' ? [l.text] : l.kind === 'row' && !l.head ? l.cells : [])) ?? []
      const where = `${q}: ${r.page}#${r.anchor}`
      if (words.length > 0) expect(words, where).toContain(r.line)
      else expect(r.line, where).toBe(r.heading)
    }
  })

  it('shows a line for a section found by its heading alone', () => {
    const r = searchHelp(sections, 'restart').find((x) => x.page === 'delivery' && x.anchor === 'server-restarted')
    expect(r?.line).toMatch(/^The notification was still waiting when Skirl stopped/)
    const docker = searchHelp(sections, 'restart').find((x) => x.page === 'docker' && x.anchor === 'setting-it-up')
    expect(docker?.line).not.toMatch(/unless-stopped/)
  })
})
