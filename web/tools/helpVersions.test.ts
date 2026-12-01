// SPDX-License-Identifier: AGPL-3.0-only

// RC1, last pass, 6: every example output in Help that says what a build of
// Skirl is (its version, its database's schema, the Go it was built with,
// a build's +commit, the Wazuh files' revision) says what this tree's code
// gives, read from the sources: VERSION (a release build prints it as it
// is), the newest migration in internal/store/migrations, go.mod and
// deploy/wazuh/custom-skirl.py's REVISION. scripts/release/helpfacts.json
// says where each one is; go run ./scripts/release install-docs writes them
// there (npm run help-senders, in the parts it writes). Anything of the kind
// in what a command prints (a ```text block), or in the shapes only Skirl's
// output has anywhere on a page, that no entry covers fails as well, so a
// new example cannot bring a value of its own. The Upgrading page's going
// back names the version published before VERSION (P1, section 2, item 4):
// scripts/release/published.json's newest older one (previous.go), so no
// example names a tag the release process will not have published.

import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { describe, expect, it } from 'vitest'
import { WAZUH_REVISION } from '../src/topic/webhookSnippets.ts'

const ROOT = new URL('../..', import.meta.url).pathname
const HELP = join(ROOT, 'docs/help')
const PAGES = readdirSync(HELP).filter((f) => f.endsWith('.md'))

export type Facts = { version: string; schema: number; go: string; filesRevision: number; previous: string }
type Fact = { in: 'output' | 'page'; is: 'version' | 'schema' | 'newer schema' | 'go' | 'files revision' | 'previous version'; pattern: string; section?: string }
const TABLE: Fact[] = JSON.parse(readFileSync(join(ROOT, 'scripts/release/helpfacts.json'), 'utf8')).facts

/** A version's place in the order VERSION goes up in: MAJOR.MINOR.PATCH, then test.N < rc.N < the release (scripts/release compareVersions). */
function order(v: string): number[] {
  const m = /^(\d+)\.(\d+)\.(\d+)(?:-(test|rc)\.(\d+))?$/.exec(v)
  if (!m) throw new Error(`not a version: ${v}`)
  return [Number(m[1]), Number(m[2]), Number(m[3]), m[4] === 'test' ? 0 : m[4] === 'rc' ? 1 : 2, Number(m[5] ?? 0)]
}
const compare = (a: string, b: string) => {
  const [x, y] = [order(a), order(b)]
  return x.map((n, i) => n - y[i]).find((d) => d !== 0) ?? 0
}

/** The version going back names (scripts/release PreviousVersion): the newest published one older than version; for a release, the newest release, if any; else version itself. */
export function previousVersion(version: string, published: string[]): string {
  const older = published.filter((p) => compare(p, version) < 0).sort(compare)
  const releases = older.filter((p) => !p.includes('-'))
  return (!version.includes('-') && releases.at(-1)) || older.at(-1) || version
}

/** This tree's facts, from their sources (as scripts/release ReadHelpFacts reads them). */
function treeFacts(): Facts {
  const version = readFileSync(join(ROOT, 'VERSION'), 'utf8').trim()
  const schema = Math.max(...readdirSync(join(ROOT, 'internal/store/migrations')).map((f) => Number(/^(\d{4})_[a-z0-9_]+\.sql$/.exec(f)?.[1] ?? 0)))
  const mod = readFileSync(join(ROOT, 'go.mod'), 'utf8')
  const go = /^toolchain (go\S+)\s*$/m.exec(mod)?.[1] ?? `go${/^go (\S+)\s*$/m.exec(mod)?.[1]}`
  const published: string[] = JSON.parse(readFileSync(join(ROOT, 'scripts/release/published.json'), 'utf8')).versions
  return { version, schema, go, filesRevision: WAZUH_REVISION, previous: previousVersion(version, published) }
}

const SOURCE: Record<Fact['is'], string> = {
  version: 'VERSION',
  schema: 'the newest migration, internal/store/migrations',
  'newer schema': 'one after the newest migration',
  go: 'go.mod',
  'files revision': 'REVISION in deploy/wazuh/custom-skirl.py',
  'previous version': 'the version published before VERSION, scripts/release/published.json',
}

function want(f: Facts, is: Fact['is']): string {
  switch (is) {
    case 'version':
      return f.version
    case 'schema':
      return String(f.schema)
    case 'newer schema':
      return String(f.schema + 1)
    case 'go':
      return f.go
    case 'files revision':
      return String(f.filesRevision)
    case 'previous version':
      return f.previous
  }
}

const FULL = String.raw`\d+\.\d+\.\d+(?:-(?:test|rc)\.\d+)?`
/** What says what a build is, in what a command prints: a version (not part of an address), a Go, a schema, a revision, a +commit. */
const IN_OUTPUT = [new RegExp(String.raw`(?<![\w.])${FULL}(?:\+[0-9A-Za-z.]+)?(?![\w.]*\d)`, 'g'), /\bgo\d+\.\d+(?:\.\d+)?\b/g, /\bschema(?: version)? \d+/g, /\brevision \d+|\bREVISION = \d+/g, /\+[0-9a-f]{7,40}\b/g]
/**
 * The shapes only Skirl's own output has, anywhere on a page: a schema, a Go,
 * a build, the files' REVISION, and the fields of Skirl's answers that say
 * what it is (/api/v1/console, ntfy's /v1/account, receipts, devices,
 * dist/build.json). A revision counts outside the parts help-senders writes,
 * which list the older ones too.
 */
const ON_PAGE = [
  /\bschema(?: version)? \d+/g,
  /\bmigrations make at version \d+/g,
  /\bgo1\.\d+(?:\.\d+)?\b/g,
  new RegExp(String.raw`${FULL}\+[0-9a-f]{7,40}\b`, 'g'),
  /\bREVISION = \d+/g,
  /"(?:version|commit|build|schema)" ?: ?"?[^",}\s]*/g,
]
const REVISION_ON_PAGE = /\brevision \d+/g
/** A pre-release's version, anywhere (an image's tag included): VERSION's own, or none once VERSION is a release. */
const PRERELEASE = /(?<![\w.])\d+\.\d+\.\d+-(?:test|rc)\.\d+(?![\w.]*\d)/g

export type Finding = { line: number; text: string; problem: string }

/** What a page says of a build that is not what facts give. */
export function scan(md: string, facts: Facts): Finding[] {
  const out: Finding[] = []
  let fence = ''
  let generated = false
  let section = ''
  md.split('\n').forEach((text, i) => {
    const line = i + 1
    const trimmed = text.trimStart()
    if (fence === '' && text.startsWith('## ')) section = text.slice(3).trim()
    if (text.startsWith('<!-- generated:')) generated = true
    if (text.startsWith('<!-- end:')) generated = false
    if (trimmed.startsWith('```')) {
      fence = fence === '' ? trimmed : ''
      return
    }
    const output = fence === '```text'
    const covered: [number, number][] = []
    for (const f of TABLE) {
      if ((f.in === 'output' && !output) || (f.section && f.section !== section)) continue
      for (const m of text.matchAll(new RegExp(f.pattern, 'g'))) {
        covered.push([m.index, m.index + m[0].length])
        const w = want(facts, f.is)
        if (m[1] !== w) out.push({ line, text: m[0].trim(), problem: `says ${m[1]} where the code gives ${w} (${SOURCE[f.is]})` })
      }
    }
    const loose = [...ON_PAGE, ...(output ? IN_OUTPUT : []), ...(generated ? [] : [REVISION_ON_PAGE])]
    for (const re of loose) {
      for (const m of text.matchAll(re)) {
        const [start, end] = [m.index, m.index + m[0].length]
        if (covered.some(([a, b]) => start < b && a < end)) continue
        covered.push([start, end])
        out.push({ line, text: m[0], problem: 'no entry of scripts/release/helpfacts.json says where it comes from' })
      }
    }
    for (const m of text.matchAll(PRERELEASE)) {
      if (m[0] !== facts.version && !covered.some(([a, b]) => m.index < b && a < m.index + m[0].length)) out.push({ line, text: m[0], problem: `a version that is not VERSION's, ${facts.version}` })
    }
  })
  return out
}

const FIX =
  'Run go run ./scripts/release install-docs (in a part a generator writes, that generator: cd web && npm run help-senders). A value no entry covers needs one in scripts/release/helpfacts.json, so it comes from the code.'

describe("Help's example outputs say what this build is", () => {
  const facts = treeFacts()

  it('reads the facts from their sources', () => {
    expect(facts.version).toMatch(/^\d+\.\d+\.\d+(-(test|rc)\.\d+)?$/)
    expect(facts.schema).toBeGreaterThanOrEqual(35)
    expect(facts.go).toMatch(/^go\d+\.\d+(\.\d+)?$/)
    expect(facts.filesRevision).toBeGreaterThanOrEqual(5)
  })

  it.each(PAGES)('%s', (page) => {
    const found = scan(readFileSync(join(HELP, page), 'utf8'), facts).map((f) => `docs/help/${page}:${f.line}: ${f.text}: ${f.problem}`)
    expect(found, FIX).toEqual([])
  })

  it('every entry of helpfacts.json is somewhere in Help, under its section if it names one', () => {
    const pages = PAGES.map((p) => readFileSync(join(HELP, p), 'utf8'))
    /** A page's text under the ## heading of that text, up to the next one. */
    const under = (md: string, section: string) => md.split(/^(?=## )/m).find((part) => part.startsWith(`## ${section}\n`)) ?? ''
    for (const f of TABLE) {
      const text = pages.map((md) => (f.section ? under(md, f.section) : md)).join('\n')
      expect(new RegExp(f.pattern, 'm').test(text), `${f.pattern}${f.section ? ` under ## ${f.section}` : ''}`).toBe(true)
    }
  })
})

// P1, section 2, item 4: going back names the version published before
// VERSION, from published.json, never 1.0.0-rc.1 (built, never published).
describe('the version going back names', () => {
  it('is the newest published one before VERSION; for a release, the newest release if there is one', () => {
    const list = ['1.0.0-rc.2', '1.0.0-rc.3', '1.0.0', '1.0.1-rc.1', '1.0.1', '1.1.0']
    expect(previousVersion('1.0.0-rc.3', ['1.0.0-rc.2'])).toBe('1.0.0-rc.2')
    expect(previousVersion('1.0.0', list)).toBe('1.0.0-rc.3')
    expect(previousVersion('1.0.1', list)).toBe('1.0.0')
    expect(previousVersion('1.0.1-rc.2', list)).toBe('1.0.1-rc.1')
    expect(previousVersion('1.2.0', list)).toBe('1.1.0')
    // The first published has none before it: itself, the one there is.
    expect(previousVersion('1.0.0-rc.2', list)).toBe('1.0.0-rc.2')
  })

  it('comes from the repository’s list, which leaves out what was never published', () => {
    const table = JSON.parse(readFileSync(join(ROOT, 'scripts/release/published.json'), 'utf8')) as { versions: string[]; never: Record<string, string> }
    expect(table.versions).toContain('1.0.0-rc.2')
    expect(table.versions).not.toContain('1.0.0-rc.1')
    expect(Object.keys(table.never)).toContain('1.0.0-rc.1')
    expect(previousVersion('1.0.0-rc.3', table.versions)).toBe('1.0.0-rc.2')
  })

  it('fails the old going back: 1.0.0, which a pre-release has not published', () => {
    // Skirl's image, put together so install-docs, which reads this file too, leaves these tags as they are.
    const image = ['ghcr.io', 'homelabza', 'skirl'].join('/')
    const facts: Facts = { version: '1.0.0-rc.3', schema: 35, go: 'go1.27.4', filesRevision: 6, previous: '1.0.0-rc.2' }
    const md = [
      '## Going back',
      'Stop Skirl, and restore the copy with the older image (here 1.0.0), straight from the volume:',
      '```sh',
      `docker run --rm --volumes-from skirl --entrypoint /skirl ${image}:1.0.0 restore --force --data-dir /data /data/backups/skirl-before-1.0.1-20261201T090000Z.db`,
      '```',
      `Then run the older version: with Docker Compose, set \`image: ${image}:1.0.0-rc.1\` in \`compose.yml\` and start it again:`,
    ].join('\n')
    expect(scan(md, facts).map((f) => `${f.line}: ${f.text}`)).toEqual([
      '2: with the older image (here 1.0.0)',
      '4: skirl-before-1.0.1-20261201T090000Z.db',
      `4: --entrypoint /skirl ${image}:1.0.0 restore`,
      `6: set \`image: ${image}:1.0.0-rc.1\` in \`compose.yml\``,
    ])
    // The same words outside Going back are not the version before: the entry holds under its heading only.
    expect(scan(md.replace('## Going back', '## Upgrading in Docker'), facts).map((f) => f.text)).toEqual(['skirl-before-1.0.1-20261201T090000Z.db', '1.0.0-rc.1'])
  })
})

describe('the check of example outputs', () => {
  const facts: Facts = { version: '1.0.0-rc.1', schema: 35, go: 'go1.27.4', filesRevision: 5, previous: '1.0.0-rc.1' }
  const problems = (md: string) => scan(md, facts).map((f) => `${f.line}: ${f.text}`)

  it('passes what the code gives', () => {
    const md = [
      '```text',
      'skirl 1.0.0-rc.1',
      'commit 3f3abf3b2e13',
      'go     go1.27.4',
      'schema 35',
      'Backed up the database (schema 35) and 3 attachment files to /var/backups/skirl-2026-12-01.tar.gz.',
      '   files: revision 5',
      'HTTP/1.1 429 Too Many Requests',
      'connect ECONNREFUSED 10.0.0.12:443 at 2026-11-28T09:00:00.000Z',
      '```',
      '"the database has schema version 36, but this skirl carries only up to 35", "migrations make at version 35"',
      'as in `1.0.0-rc.1+97140aeda559`; "Its files are revision 5, the current one: nothing to repeat"',
      'Upgrading from 1.0.0 to 1.0.1; the GNU Affero General Public License, version 3; up to 64 letters.',
    ].join('\n')
    expect(problems(md)).toEqual([])
  })

  it('fails the old pages: schema 13 and skirl 1.0.0 at VERSION 1.0.0-rc.1', () => {
    const md = ['```text', 'skirl 1.0.0', 'schema 13', '```', '', '```text', 'Restored the database and 3 attachment files (schema 13) into /var/lib/skirl.', '```'].join('\n')
    expect(problems(md)).toEqual(['2: skirl 1.0.0', '3: schema 13', '7: (schema 13)'])
  })

  it('fails a stale value planted anywhere a fact is', () => {
    expect(problems('"the database has schema version 13, but this skirl carries only up to 12"')).toEqual(['1: has schema version 13, but this skirl', '1: this skirl carries only up to 12'])
    expect(problems('as in `1.0.0+97140aeda559`.')).toEqual(['1: `1.0.0+97140aeda559`'])
    expect(problems('```text\ngo     go1.26.2\n```')).toEqual(['2: go     go1.26.2'])
    expect(problems('"Its files are revision 4, the current one: nothing to repeat"')).toEqual(['1: Its files are revision 4, the current one'])
    expect(problems('<!-- generated:steps -->\n   ```text\n   files: revision 4\n   ```\n<!-- end:steps -->')).toEqual(['3: files: revision 4'])
  })

  it('fails a version, schema, Go, build or revision no entry covers', () => {
    expect(problems('```text\nSkirl 1.0.0-rc.1 is up\n```')).toEqual(['2: 1.0.0-rc.1'])
    expect(problems('```text\nskirl-docker 1.0.0-rc.1+4fade8c10038\n```')).toEqual(['2: 1.0.0-rc.1+4fade8c10038'])
    expect(problems('It was built with go1.27.4.')).toEqual(['1: go1.27.4'])
    expect(problems('The database is at schema version 35 now.')).toEqual(['1: schema version 35'])
    expect(problems('The files are revision 5.')).toEqual(['1: revision 5'])
    expect(problems('```json\n{"version":"1.0.0-rc.1","schema":35}\n```')).toEqual(['2: "version":"1.0.0-rc.1', '2: "schema":35'])
    expect(problems('From 1.0.0-rc.0 or 1.0.0-test.14 to 1.0.0-rc.1, the image skirl:1.0.0-rc.1.')).toEqual(['1: 1.0.0-rc.0', '1: 1.0.0-test.14'])
    // In a part help-senders writes, an older revision is history, not a stale one.
    expect(problems('<!-- generated:upgrades -->\nFiles say their revision from revision 5 on.\n<!-- end:upgrades -->')).toEqual([])
  })
})
