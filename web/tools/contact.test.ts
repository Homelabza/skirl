// SPDX-License-Identifier: AGPL-3.0-only

// How to reach the project (docs/specs/RC1.md, 1.6): wherever a person is
// told how to reach it (an issue on GitHub, its private vulnerability
// reporting, mail), the support address is there too, for someone without a
// GitHub account; and nowhere is a response time promised beside it. This
// finds every such place in what a person reads (the README, SECURITY.md,
// CONTRIBUTING.md, the changelog, docs/ and Help, and the app's own text)
// and checks each. A place is a paragraph of a Markdown file, or a whole
// source file of the app. Not read: docs/SPEC.md, docs/specs/, docs/security/
// and docs/testing/, the owner's working records, not instructions to anyone.
// The project's commit address is no way to reach it: it may stand only
// beside commits, and never as an address to write to.

import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { describe, expect, it } from 'vitest'

const ROOT = new URL('../..', import.meta.url).pathname
const ADDRESS = 'support@skirl.app'

/**
 * The address the project's commits carry, read from the one place it is
 * written (scripts/goingpublic/commit-address.txt: its one line that is not
 * a comment). It says who made a commit.
 */
const COMMIT_ADDRESS = readFileSync(join(ROOT, 'scripts/goingpublic/commit-address.txt'), 'utf8')
  .split('\n')
  .map((l) => l.trim())
  .filter((l) => l !== '' && !l.startsWith('#'))
  .join('\n')
const commitAddress = new RegExp(COMMIT_ADDRESS.replace(/[.+]/g, '\\$&'), 'gi')

/** Words that tell a person how to reach the project. */
const CHANNEL = [
  /github\.com\/homelabza\/skirl\/issues/i,
  /\b(?:open|file|raise) an issue\b/i,
  /\bwelcome as issues\b|\bissues are welcome\b|\b(?:report|reported|file|filed) (?:\w+ )?as an issue\b/i,
  /\ban issue (?:form )?on (?:GitHub|this repository)\b/i,
  /\bReport a vulnerability\b/,
  /\bprivate vulnerability reporting\b/i,
  /@skirl\.app\b/i,
  /\b(?:e-?mail|mail|write to|contact) (?:us|the project|the owner|its owner|the maintainers?)\b/i,
  /\]\(mailto:|<[\w.+-]+@[\w-]+(?:\.[\w-]+)+>|href="mailto:/i, // a mail link of any address
  /\bGitHub Discussions\b/i,
]

/** A response time: "we reply within two days", "24 hours", "an answer in 3 working days". */
const PROMISE = [
  /\b(?:respond|reply|replies|answer|get back)\w*\b[^.\n]{0,40}\bwithin\b/i,
  /\b(?:24|48|72) hours\b/i,
  /\b(?:with)?in\b[^.\n]{0,20}\b(?:hours?|days?|weeks?)\b/i,
  /\b\d+ (?:business|working) days?\b/i,
]

/**
 * Places that name a channel without telling anyone to use it, each with
 * why: Privacy lists what in the app opens another site.
 */
const NOT_TELLING = [{ file: 'docs/help/privacy.md', has: 'open GitHub when you click them' }]

type Place = { where: string; text: string }

/** The paragraphs of a Markdown file. */
function paragraphs(file: string, md: string): Place[] {
  let line = 1
  const out: Place[] = []
  for (const block of md.split(/\n[ \t]*\n/)) {
    out.push({ where: `${file}:${line}`, text: block })
    line += block.split('\n').length + 1
  }
  return out
}

/** Whether a place tells a person how to reach the project; the commit address does not. */
const tellsHow = (p: Place) => CHANNEL.some((re) => re.test(p.text.replace(commitAddress, '')))

/** What is wrong with a place that names the commit address: it is not beside commits, or it is offered to write to. */
function commitAddressProblems(p: Place): string[] {
  if (!p.text.match(commitAddress)) return []
  const out: string[] = []
  if (!/\bcommit|\buser\.email\b|\bGIT_(?:AUTHOR|COMMITTER)_EMAIL\b/i.test(p.text)) {
    out.push(`${p.where}: names ${COMMIT_ADDRESS}, the commits' address, but not beside commits`)
  }
  const link = new RegExp(`mailto:${commitAddress.source}|<${commitAddress.source}>`, 'i')
  if (link.test(p.text)) out.push(`${p.where}: offers ${COMMIT_ADDRESS}, the commits' address, to write to`)
  return out
}

/** What is wrong with a place that tells how to reach the project: no address, or a promise of time. */
function problems(p: Place): string[] {
  const out: string[] = []
  if (!p.text.includes(ADDRESS)) out.push(`${p.where}: says how to reach the project, without ${ADDRESS}`)
  for (const re of PROMISE) {
    const m = re.exec(p.text)
    if (m) out.push(`${p.where}: promises a response time beside the contact: "${m[0]}"`)
  }
  // Any other address, or a mail link with more than the address; examples
  // (example.com and the like) are no one's.
  for (const m of p.text.matchAll(/mailto:[^\s)"'>\]]*|[\w.+-]+@[\w-]+(?:\.[\w-]+)+/gi)) {
    const bare = m[0].replace(/^mailto:/i, '')
    if (bare.toLowerCase() === COMMIT_ADDRESS.toLowerCase()) continue // commitAddressProblems
    if (bare !== ADDRESS && !/@(?:[\w-]+\.)*example(?:\.(?:com|org|net))?$/i.test(bare)) out.push(`${p.where}: "${m[0]}", not ${ADDRESS}`)
  }
  return out
}

function files(dir: string, keep: (name: string) => boolean, skip: string[] = []): string[] {
  return readdirSync(join(ROOT, dir), { withFileTypes: true }).flatMap((e) => {
    const rel = join(dir, e.name)
    if (skip.includes(rel)) return []
    if (e.isDirectory()) return files(rel, keep, skip)
    return keep(e.name) ? [rel] : []
  })
}

/** Every place a person reads, as the test sees them. */
function places(): Place[] {
  const markdown = [
    'README.md',
    'SECURITY.md',
    'CONTRIBUTING.md',
    'CHANGELOG.md',
    ...files('docs', (n) => n.endsWith('.md') && n !== 'SPEC.md', ['docs/specs', 'docs/security', 'docs/testing']),
  ]
  const app = files('web/src', (n) => /\.tsx?$/.test(n) && !/\.test\.tsx?$/.test(n))
  return [
    ...markdown.flatMap((f) => paragraphs(f, readFileSync(join(ROOT, f), 'utf8'))),
    ...app.map((f) => ({ where: f, text: readFileSync(join(ROOT, f), 'utf8') })),
  ].filter((p) => !NOT_TELLING.some((n) => p.where.startsWith(`${n.file}:`) && p.text.includes(n.has)))
}

describe('how to reach the project', () => {
  const found = places().filter(tellsHow)

  it('is found where the project says it', () => {
    const where = new Set(found.map((p) => p.where.replace(/:\d+$/, '')))
    for (const f of ['README.md', 'SECURITY.md', 'CONTRIBUTING.md', 'docs/help/connecting.md', 'web/src/routes/Connect.tsx']) {
      expect(where, `${f}: no place there says how to reach the project any more`).toContain(f)
    }
  })

  it(`names ${ADDRESS} wherever it is told, and promises no response time`, () => {
    expect(found.flatMap(problems)).toEqual([])
  })

  it(`names ${COMMIT_ADDRESS} only beside commits, never as an address to write to`, () => {
    expect(COMMIT_ADDRESS).toMatch(/^[\w.+-]+@[\w-]+(?:\.[\w-]+)+$/)
    expect(places().flatMap(commitAddressProblems)).toEqual([])
    expect(places().some((p) => p.where.startsWith('CONTRIBUTING.md:') && p.text.includes(COMMIT_ADDRESS))).toBe(true)
  })

  it('catches what it is for', () => {
    const p = (text: string): Place => ({ where: 'x.md:1', text })
    expect(tellsHow(p('Bugs: open an issue on GitHub.'))).toBe(true)
    expect(tellsHow(p('Bug reports are welcome as issues.'))).toBe(true)
    expect(tellsHow(p('See https://github.com/homelabza/skirl/issues/new.'))).toBe(true)
    expect(tellsHow(p('On the Security tab, choose Report a vulnerability.'))).toBe(true)
    expect(tellsHow(p('Write to the owner.'))).toBe(true)
    expect(tellsHow(p('Issues are welcome; pull requests are not.'))).toBe(true)
    expect(tellsHow(p('An issue opened or reopened in GitLab arrives as a message.'))).toBe(false)
    expect(tellsHow(p('Work items count as issues.'))).toBe(false)
    expect(problems(p('Bugs: open an issue.'))).toEqual([`x.md:1: says how to reach the project, without ${ADDRESS}`])
    const promised = (text: string) => problems(p(text)).some((x) => x.includes('promises a response time'))
    expect(promised(`Write to ${ADDRESS}; we reply within two days.`)).toBe(true)
    expect(promised(`Write to ${ADDRESS}. Every report gets an answer in 24 hours.`)).toBe(true)
    expect(promised(`Write to ${ADDRESS}: we respond to every report within a week.`)).toBe(true)
    expect(promised(`Mail ${ADDRESS}: we aim to answer in two days.`)).toBe(true)
    expect(promised(`Write to ${ADDRESS}: replies take 3 working days.`)).toBe(true)
    expect(problems(p(`Write to [${ADDRESS}](mailto:${ADDRESS}) or to owner@skirl.app.`))).toEqual(['x.md:1: "owner@skirl.app", not support@skirl.app'])
    expect(problems(p(`Write to [us](mailto:${ADDRESS}?subject=Skirl).`))).toEqual([`x.md:1: "mailto:${ADDRESS}?subject=Skirl", not ${ADDRESS}`])
    expect(problems(p(`Write to ${ADDRESS}. Reports are looked at as they arrive.`))).toEqual([])
    expect(tellsHow(p('Questions: [mail me](mailto:someone@elsewhere.dev).'))).toBe(true)
    expect(problems(p('Questions: <someone@elsewhere.dev>.'))).toEqual(['x.md:1: says how to reach the project, without support@skirl.app', 'x.md:1: "someone@elsewhere.dev", not support@skirl.app'])
    expect(tellsHow(p('Ask in GitHub Discussions.'))).toBe(true)
    expect(problems(p(`Write to ${ADDRESS}, or see mailto:ops@example.com in the examples.`))).toEqual([])
    const commits = p(`The project's commits carry \`${COMMIT_ADDRESS}\`.`)
    expect(tellsHow(commits)).toBe(false)
    expect(commitAddressProblems(commits)).toEqual([])
    expect(commitAddressProblems(p(`git config user.email ${COMMIT_ADDRESS}`))).toEqual([])
    expect(commitAddressProblems(p(`Questions: write to ${COMMIT_ADDRESS}.`))).toEqual([
      `x.md:1: names ${COMMIT_ADDRESS}, the commits' address, but not beside commits`,
    ])
    expect(commitAddressProblems(p(`About a commit, mail [us](mailto:${COMMIT_ADDRESS}).`))).toEqual([
      `x.md:1: offers ${COMMIT_ADDRESS}, the commits' address, to write to`,
    ])
    expect(problems(p(`About a commit, mail [us](mailto:${COMMIT_ADDRESS}).`))).toEqual([`x.md:1: says how to reach the project, without ${ADDRESS}`])
    expect(commitAddressProblems(p(`Commit questions: <${COMMIT_ADDRESS}>.`))).toEqual([
      `x.md:1: offers ${COMMIT_ADDRESS}, the commits' address, to write to`,
    ])
  })
})
