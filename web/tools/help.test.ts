// SPDX-License-Identifier: AGPL-3.0-only

// docs/specs/T1a.md, section 6, and docs/specs/T2.md, sections 3 and 5:
// every help page in docs/help/ is listed in the app (src/help/pages.ts and
// the index, src/help/contents.ts) and every listed one exists; every
// in-app link to a help page and heading resolves, and so does every link
// between help pages; no page has two headings with one anchor (the app's
// anchors are GitHub's).

import { existsSync, readdirSync, readFileSync, statSync } from 'node:fs'
import { join, relative } from 'node:path'
import { describe, expect, it } from 'vitest'
import { HELP_CONTENTS, HELP_GROUPS } from '../src/help/contents.ts'
import { helpLinkTarget } from '../src/help/links.ts'
import { HELP_PAGE_IDS } from '../src/help/pages.ts'
import { anchorsOf, slug } from '../src/lib/slug.ts'

const ROOT = new URL('../..', import.meta.url).pathname
const HELP = join(ROOT, 'docs/help')
const SRC = join(ROOT, 'web/src')

const listed: string[] = [...HELP_PAGE_IDS]
const files = readdirSync(HELP)
  .filter((f) => f.endsWith('.md'))
  .map((f) => f.slice(0, -3))

function sources(dir: string): string[] {
  return readdirSync(dir).flatMap((name) => {
    const p = join(dir, name)
    if (statSync(p).isDirectory()) return sources(p)
    return /\.tsx?$/.test(name) && !/\.test\.tsx?$/.test(name) ? [p] : []
  })
}

/** Every in-app help link: <LearnMore page= heading=>, helpHref('…', '…') and '/help/…#…' literals. */
function links(): { file: string; page: string; heading?: string }[] {
  const out: { file: string; page: string; heading?: string }[] = []
  for (const file of sources(SRC)) {
    const text = readFileSync(file, 'utf8')
    for (const m of text.matchAll(/<LearnMore\s+page="([a-z-]+)"(?:\s+heading="([a-z0-9_-]+)")?/g)) out.push({ file, page: m[1], heading: m[2] })
    for (const m of text.matchAll(/helpHref\('([a-z-]+)'(?:,\s*'([a-z0-9_-]+)')?\)/g)) out.push({ file, page: m[1], heading: m[2] })
    for (const m of text.matchAll(/['"`]\/help\/([a-z-]+)(?:#([a-z0-9_-]+))?['"`]/g)) out.push({ file, page: m[1], heading: m[2] })
  }
  return out
}

// RC1 review: Help and the app describe the product, not the builds the
// owner tested before the first release candidate (1.0.0-test.1 to
// 1.0.0-test.14, never published; docs/testing/test-builds.md is their
// record and their upgrade notes). No help page and no file of the app
// names one: not as 1.0.0-test.N, not as test.N, not as test1.
const TEST_BUILD = /\b\d+\.\d+\.\d+-test\.(?:\d+|N)\b|(?<![\w.-])[Tt]est\.(?:\d+|N)\b|\b[Tt]est\d+\b/

// The files another part of the RC1 review rewrites, with the number of
// lines in each that still name a test build; a file's entry goes once it
// names none. Builder WZ gives the Wazuh files a revision of their own in
// place of the release they are from: the script (FILES) and its copy, the
// releases the Send tab lists (upgrades/wazuh.json, upgrades.ts), Help's
// "After an upgrade" table and the Send tab's notes that Help quotes.
const pendingTestBuilds: Record<string, number> = {}

function allFiles(dir: string): string[] {
  return readdirSync(dir).flatMap((name) => {
    const p = join(dir, name)
    return statSync(p).isDirectory() ? allFiles(p) : [p]
  })
}

/** The lines of each help page and app file that name a test build. */
function testBuilds(): Record<string, string[]> {
  const found: Record<string, string[]> = {}
  for (const file of [...allFiles(HELP), ...allFiles(SRC)]) {
    const rel = relative(ROOT, file)
    readFileSync(file, 'utf8')
      .split('\n')
      .forEach((l, i) => {
        const m = TEST_BUILD.exec(l)
        if (m) (found[rel] ??= []).push(`${rel}:${i + 1}: ${m[0]} in ${JSON.stringify(l.trim().slice(0, 100))}`)
      })
  }
  return found
}

describe('help pages', () => {
  it('and the app name no test build', () => {
    const problems: string[] = []
    for (const [rel, lines] of Object.entries(testBuilds()).sort()) {
      const n = pendingTestBuilds[rel]
      if (n === lines.length) continue
      if (n !== undefined && lines.length < n) problems.push(`${rel} has ${lines.length} lines naming a test build now, and pendingTestBuilds says ${n}: lower it to ${lines.length}`)
      else problems.push(`a test build, which Help and the app do not name (say what is true of the product; upgrade notes for test builds are docs/testing/test-builds.md's):\n\t${lines.join('\n\t')}`)
    }
    const now = testBuilds()
    for (const [rel, n] of Object.entries(pendingTestBuilds)) if (!now[rel]) problems.push(`${rel} names no test build now (pendingTestBuilds has it at ${n}): remove its entry`)
    expect(problems).toEqual([])
  })

  it('find a test build however it is written', () => {
    for (const s of ['since 1.0.0-test.12, X', 'an install set up before 1.0.0-test.12', 'the 1.0.0-test.N builds', 'the test.14 database', 'upgrading from test.N', 'Skirl test1', '(test.8)'])
      expect(s, s).toMatch(TEST_BUILD)
    for (const s of ['1.0.0-rc.1', 'test-builds.md', 'e2e.test.ts', 'a test build', 'test-1', 'latest.1', 'attest.2'])
      expect(s, s).not.toMatch(TEST_BUILD)
  })

  // RC1 review: a quoted sentence that ends the sentence around it ends it
  // once ('the page says "Saved."', not '"Saved.".').
  it('end a quoted sentence once', () => {
    const found: string[] = []
    for (const f of files) {
      const md = readFileSync(join(HELP, `${f}.md`), 'utf8').replace(/^[ \t]*```[\s\S]*?^[ \t]*```$/gm, (b) => b.replace(/[^\n]/g, ''))
      md.split('\n').forEach((l, i) => {
        for (const m of l.replace(/`[^`\n]*`/g, '``').matchAll(/[.!?:]["”]\./g)) found.push(`docs/help/${f}.md:${i + 1}: ${m[0]}`)
      })
    }
    expect(found).toEqual([])
  })

  // RC1 review: the generated flag tables had a fourth column without a
  // heading, and so did Diagnostics' Deliveries table. (A table's corner,
  // above a column of row names, may stay empty.)
  it('give every column of a table a heading', () => {
    const found: string[] = []
    for (const f of files) {
      const lines = readFileSync(join(HELP, `${f}.md`), 'utf8').split('\n')
      lines.forEach((l, i) => {
        if (!/^\|[-:| ]+\|$/.test(lines[i + 1] ?? '') || !l.startsWith('|')) return
        const cells = l.trim().replace(/^\||\|$/g, '').split(/(?<!\\)\|/)
        if (cells.slice(1).some((c) => !c.trim())) found.push(`docs/help/${f}.md:${i + 1}: ${l}`)
      })
    }
    expect(found).toEqual([])
  })

  // RC1: a quoted message is the message as it arrives, a line each. Markdown
  // joins a quote's lines into one, unless each ends in a backslash; and a
  // line of its own that starts with "- " would become a list.
  it('keep the lines of every message they show', () => {
    const found: string[] = []
    for (const f of files) {
      const lines = readFileSync(join(HELP, `${f}.md`), 'utf8').split('\n')
      lines.forEach((l, i) => {
        if (!l.startsWith('>') || l.trim() === '>') return
        const next = lines[i + 1] ?? ''
        if (next.startsWith('>') && next.trim() !== '>' && !l.endsWith('\\')) found.push(`docs/help/${f}.md:${i + 1}: a line of a message without \\ at its end`)
        if (/^>\s*[-*+]\s/.test(l)) found.push(`docs/help/${f}.md:${i + 1}: a line of a message that Markdown makes a list (write \\-)`)
      })
    }
    expect(found).toEqual([])
  })

  it('lists every page in docs/help, and only those', () => {
    expect([...listed].sort()).toEqual([...files].sort())
    expect(listed.length).toBeGreaterThanOrEqual(40)
  })

  it('has every page in the index, in order, under a group, with its own title and one line', () => {
    expect(HELP_CONTENTS.map((p) => p.id)).toEqual(listed)
    expect(HELP_GROUPS.map((g) => g.title)).toEqual(['Using Skirl', 'Connecting things', 'Running Skirl'])
    // The groups in order: the pages of one group together.
    const order = HELP_CONTENTS.map((p) => HELP_GROUPS.findIndex((g) => g.id === p.group))
    expect(order).toEqual([...order].sort((a, b) => a - b))
    for (const p of HELP_CONTENTS) {
      // The first line, after a comment saying a page is generated.
      const first = readFileSync(join(HELP, `${p.id}.md`), 'utf8').replace(/^<!--[\s\S]*?-->\s*/, '').split('\n')[0]
      expect(first, `docs/help/${p.id}.md's title`).toBe(`# ${p.title}`)
      expect(p.line, p.id).toMatch(/^[A-Z“].{10,110}\.$/)
    }
  })

  it('resolves every link between help pages, and to the rest of docs/', () => {
    for (const f of files) {
      const md = readFileSync(join(HELP, `${f}.md`), 'utf8').replace(/```[\s\S]*?```/g, '')
      for (const m of md.matchAll(/\]\(([^)\s]+)\)/g)) {
        const href = m[1]
        if (/^https?:\/\//.test(href)) continue
        const where = `docs/help/${f}.md: ${href}`
        const own = /^#([\w-]+)$/.exec(href)
        if (own) {
          expect([...anchorsOf(readFileSync(join(HELP, `${f}.md`), 'utf8'))], where).toContain(own[1])
          continue
        }
        const page = /^([a-z-]+)\.md(?:#([\w-]+))?$/.exec(href)
        if (page) {
          expect(files, where).toContain(page[1])
          if (page[2]) expect([...anchorsOf(readFileSync(join(HELP, `${page[1]}.md`), 'utf8'))], where).toContain(page[2])
          continue
        }
        // A licence: the root file on GitHub, this server's copy in the app.
        const served = helpLinkTarget(href)
        if (served && 'file' in served) {
          expect(existsSync(join(HELP, href)), where).toBe(true)
          continue
        }
        const doc = /^\.\.\/([\w/.-]+\.md)(?:#([\w-]+))?$/.exec(href)
        expect(doc, `${where}: a help page (x.md), a doc (../x.md), a licence (../../LICENSE) or an https address`).toBeTruthy()
        if (!doc) continue
        const path = join(ROOT, 'docs', doc[1])
        expect(existsSync(path), where).toBe(true)
        if (doc[2] && existsSync(path)) expect([...anchorsOf(readFileSync(path, 'utf8'))], where).toContain(doc[2])
      }
    }
  })

  it('has unique heading anchors on each page', () => {
    for (const f of files) {
      const md = readFileSync(join(HELP, `${f}.md`), 'utf8')
      const headings = [...md.replace(/```[\s\S]*?```/g, '').matchAll(/^#{1,6}\s+(.*?)\s*$/gm)].map((m) => slug(m[1].replace(/`/g, '')))
      expect(new Set(headings).size, `${f}.md`).toBe(headings.length)
    }
  })

  it('resolves every in-app help link to a page and heading', () => {
    const all = links()
    // Topics, a topic's Send tab, the template editor, Tokens, Settings →
    // Notifications and Diagnostics at least.
    expect(all.length).toBeGreaterThanOrEqual(7)
    for (const l of all) {
      const where = `${l.file.slice(SRC.length + 1)}: /help/${l.page}${l.heading ? `#${l.heading}` : ''}`
      expect(files, where).toContain(l.page)
      if (l.heading) expect([...anchorsOf(readFileSync(join(HELP, `${l.page}.md`), 'utf8'))], where).toContain(l.heading)
    }
  })

  it('makes the anchors GitHub makes', () => {
    expect(slug('When yours is not listed')).toBe('when-yours-is-not-listed')
    expect(slug('Title, priority and tags')).toBe('title-priority-and-tags')
    expect(slug('What "received" means')).toBe('what-received-means')
    // Typographic quotes in a heading keep the anchor its straight ones made.
    expect(slug('What “received” means')).toBe('what-received-means')
    expect(slug('How “received” is confirmed')).toBe('how-received-is-confirmed')
    expect(slug('Tokens and access: [roles](x.md)')).toBe('tokens-and-access-roles')
    expect([...anchorsOf('# A\n## B\n```\n# not a heading\n```\n## B\n')]).toEqual(['a', 'b', 'b-1'])
  })
})
