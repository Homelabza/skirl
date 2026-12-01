// SPDX-License-Identifier: AGPL-3.0-only

// docs/specs/T2.md, section 5: Help's search, over the real pages, finds
// "quiet hours", "rate limit", "Wazuh", "restart", an admin setting by its
// label and an error by its text, among its first results. e2e/help.spec.ts
// does the same in the browser.

import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { describe, expect, it } from 'vitest'
import { HELP_CONTENTS } from '../src/help/contents.ts'
import { withoutComments } from '../src/help/comments.ts'
import { excerpt, plain, queryWords, searchHelp, sectionsOf, shownLine } from '../src/help/search.ts'

const HELP = new URL('../../docs/help', import.meta.url).pathname
const markdown = new Map(HELP_CONTENTS.map((p) => [p.id, readFileSync(join(HELP, `${p.id}.md`), 'utf8')]))
const sections = HELP_CONTENTS.flatMap((p) => sectionsOf(p.id, p.title, markdown.get(p.id) ?? ''))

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
    ['Keep messages', /^admin-settings#keep-messages$/],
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
      const words = s?.lines.flatMap((l) => (l.kind === 'prose' ? [shownLine(l)] : l.kind === 'row' && !l.head ? l.cells : [])) ?? []
      const where = `${q}: ${r.page}#${r.anchor}`
      if (words.length > 0) expect(words, where).toContain(r.line)
      else expect(r.line, where).toBe(r.heading)
    }
  })

  // SEC4: Help takes its comments out until none is left (src/help/
  // comments.ts), where it took them out once. No page has a comment that
  // taking out another makes, so no page reads differently for it.
  it('no page has a comment inside a comment', () => {
    for (const [page, md] of markdown) {
      expect(withoutComments(md), page).toBe(md.replace(/<!--[\s\S]*?-->/g, ''))
      expect(withoutComments(md, { lineEnd: true }), page).toBe(md.replace(/<!--[\s\S]*?-->\n?/g, ''))
    }
  })

  // RC4: "restart" showed "and restart Skirl, which then makes it private
  // itself. …" (Backup and restore): the sentence starts before a command.
  // Every line a search can show, for any word of any line of a section: a
  // paragraph is shown from the start of a sentence, so it starts with no
  // small letter but in a name or in code; a list item, a quote (a message
  // as it reads) or a table's cell is shown from its own start.
  it('every excerpt starts a sentence, a list item, a quote or a cell', () => {
    // Names written in small letters that start a sentence in Help.
    const NAMES = new Set(['curl', 'iPhones', 'ntfy', "ntfy's", 'skirl'])
    const problems = new Set<string>()
    let shown = 0
    for (const s of sections) {
      const md = markdown.get(s.page) ?? ''
      const raws = withoutComments(md).split('\n').map((r) => r.trim())
      // Each word of its text and its tables once, as search reads it
      // ("restart," and "restart" are one), and one in none of them, as a
      // word found only in code or the heading is: the section's first line.
      const words = new Map<string, string[][]>([['', [['zzqqzz']]]])
      for (const t of new Set(s.lines.flatMap((l) => (l.kind === 'code' ? [] : l.text.toLowerCase().split(/\s+/))))) {
        const q = queryWords(t)
        if (q.length > 0) words.set(q.join(' '), q)
      }
      for (const w of words.values()) {
        const line = excerpt(s.lines, w)
        if (!line || s.lines.some((l) => l.kind === 'row' && l.cells.includes(line))) continue
        shown++
        const l = s.lines.find((x) => x.kind === 'prose' && shownLine(x) === line)
        const raw = l && raws.find((r) => plain(r) === l.text && !r.startsWith('|'))
        if (!l || raw === undefined) {
          problems.add(`${s.page}#${s.anchor}: "${line.slice(0, 60)}" is not a line of the page`)
          continue
        }
        if (/^([-*+]|\d+\.)\s|^>/.test(raw)) continue
        const first = /^\S+/.exec(line)?.[0].replace(/[,.:;]+$/, '') ?? ''
        if (/^\p{Ll}/u.test(first) && !NAMES.has(first) && !md.includes(`\`${first}`)) problems.add(`${s.page}#${s.anchor}: "${line.slice(0, 60)}…" starts mid-sentence`)
      }
    }
    expect([...problems]).toEqual([])
    // Every page was looked at: thousands of excerpts.
    expect(shown).toBeGreaterThan(5000)
  }, 60_000)

  it('shows a line for a section found by its heading alone', () => {
    const r = searchHelp(sections, 'restart').find((x) => x.page === 'delivery' && x.anchor === 'server-restarted')
    expect(r?.line).toMatch(/^The notification was still waiting when Skirl stopped/)
    const docker = searchHelp(sections, 'restart').find((x) => x.page === 'docker' && x.anchor === 'setting-it-up')
    expect(docker?.line).not.toMatch(/unless-stopped/)
  })
})
