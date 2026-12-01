// SPDX-License-Identifier: AGPL-3.0-only

// One word for one thing (the RC1 review's walk through every page found
// three names for a priority and two forms of link into Help):
//
// - A priority has one name, from web/src/lib/priority.ts, and with its
//   number reads "4 High". The app shows a priority only through that file;
//   Help writes it the same way. cmd/skirl/wording_test.go holds what the
//   server and the commands print to the same.
// - Every link from the app into Help reads "Learn more", after the
//   sentence it explains, made by LearnMore or HelpEntry. One block never
//   has two (the layout test, e2e/layoutChecks.ts).
// - The other words the walk-through found, each now said one way.

import { readdirSync, readFileSync, statSync } from 'node:fs'
import { join, relative } from 'node:path'
import { createElement as h } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { MemoryRouter } from 'react-router'
import { parseAst } from 'vite'
import { describe, expect, it } from 'vitest'
import { HelpEntry } from '../src/components/HelpEntry.tsx'
import { LearnMore } from '../src/components/LearnMore.tsx'
import * as priority from '../src/lib/priority.ts'
import { PRIORITIES, priorityLabel, priorityText, statusText } from '../src/lib/priority.ts'
import { SignedInAs } from '../src/routes/Settings.tsx'

const ROOT = new URL('../..', import.meta.url).pathname
const HELP = join(ROOT, 'docs/help')
const SRC = join(ROOT, 'web/src')

function sources(dir: string): string[] {
  return readdirSync(dir).flatMap((name) => {
    const p = join(dir, name)
    if (statSync(p).isDirectory()) return sources(p)
    return /\.tsx?$/.test(name) && !/\.test\.tsx?$/.test(name) ? [p] : []
  })
}

type Node = { type: string; start: number; [key: string]: unknown }

/** Every piece of text in a source file: string literals, templates (an expression as X) and JSX text. */
function textsOf(file: string): { text: string; at: number }[] {
  const src = readFileSync(file, 'utf8')
  const ast = parseAst(src, { lang: file.endsWith('.tsx') ? 'tsx' : 'ts' }) as unknown as Node
  const out: { text: string; at: number }[] = []
  const line = (pos: number) => src.slice(0, pos).split('\n').length
  const walk = (n: unknown) => {
    if (!n || typeof n !== 'object') return
    if (Array.isArray(n)) return n.forEach(walk)
    const node = n as Node
    if (node.type === 'Literal' && typeof node.value === 'string') out.push({ text: node.value, at: line(node.start) })
    if (node.type === 'TemplateLiteral') out.push({ text: (node.quasis as Node[]).map((q) => (q.value as { cooked: string }).cooked).join('X'), at: line(node.start) })
    if (node.type === 'JSXElement' || node.type === 'JSXFragment') {
      const kids = (node.children as Node[]) ?? []
      const text = kids
        .map((c) => (c.type === 'JSXText' ? String(c.value) : c.type === 'JSXExpressionContainer' ? 'X' : ' '))
        .join('')
        .replace(/\s+/g, ' ')
      if (text.trim()) out.push({ text, at: line(node.start) })
    }
    for (const [k, v] of Object.entries(node)) if (k !== 'type' && k !== 'start' && k !== 'end') walk(v)
  }
  walk(ast)
  return out
}

// ---- Priorities -----------------------------------------------------------

const NAMES = ['Min', 'Low', 'Default', 'High', 'Urgent']
const WORDS = 'min|low|default|high|urgent|max|everything|lowest|highest|normal'
/** A priority's number and a name in another form than "4 High". */
const OTHER_FORMS: [RegExp, string][] = [
  // "1 · everything", "5, urgent", "3 · Default", "1 (min)", "4 - high"
  [new RegExp(`\\b[1-5]\\s*(?:[·,:–—(]|\\s-)\\s*(?:${WORDS})\\b`, 'i'), 'a number and a name with a mark between'],
  // "high (4)", "normal (3)", "the default (3)"
  [new RegExp(`\\b(?:${WORDS})\\s*\\(\\s*[1-5]\\s*\\)`, 'i'), 'a name with its number in brackets'],
  // "4 high", "5 urgent only" ("5 min" is five minutes)
  [/\b[1-5] (?:low|default|high|urgent|max|everything)\b/, 'a name in small letters'],
]
/** "4 High", the one form. */
const ONE_FORM = /\b([1-5]) (Min|Low|Default|High|Urgent)\b/g

function otherForms(text: string): string[] {
  const found = OTHER_FORMS.filter(([re]) => re.test(text)).map(([, why]) => why)
  for (const m of text.matchAll(ONE_FORM)) if (NAMES[Number(m[1]) - 1] !== m[2]) found.push(`${m[0]}: ${m[1]} is ${NAMES[Number(m[1]) - 1]}`)
  return found
}

/** The help pages' prose: code blocks, inline code and comments out, links as their text. */
function helpProse(): { where: string; text: string }[] {
  return readdirSync(HELP)
    .filter((f) => f.endsWith('.md'))
    .flatMap((f) => {
      const md = readFileSync(join(HELP, f), 'utf8')
        .replace(/^[ \t]*```[\s\S]*?^[ \t]*```$/gm, (b) => b.replace(/[^\n]/g, ''))
        .replace(/<!--[\s\S]*?-->/g, (c) => c.replace(/[^\n]/g, ''))
      return md.split('\n').map((l, i) => ({ where: `docs/help/${f}:${i + 1}`, text: l.replace(/`[^`\n]*`/g, '``').replace(/\]\([^)]*\)/g, ']') }))
    })
}

/** Where the app may write a priority's name as a word of its own, and why it is not a priority's name there. */
const NAME_ELSEWHERE: { file: string; text: string; why: string }[] = [
  { file: 'web/src/components/Filters.tsx', text: 'Urgent', why: 'the Urgent filter (priority 4 and 5), a filter of the inbox' },
  { file: 'web/src/components/Sidebar.tsx', text: 'Urgent', why: 'the same filter, in the sidebar' },
]

describe('a priority', () => {
  it('has one name each, and reads "4 High" with its number', () => {
    expect(PRIORITIES.map(priorityText)).toEqual(['1 Min', '2 Low', '3 Default', '4 High', '5 Urgent'])
    expect(priorityText(undefined)).toBe('3 Default')
    expect(priorityText(9)).toBe('3 Default')
    expect(priorityLabel(5)).toBe('Priority 5 Urgent')
    expect(statusText({ priority: 5, read: false })).toBe('Urgent · unread')
    expect(statusText({ priority: 4, read: true })).toBe('High')
    // No table of names to put beside a number some other way ({v}, {NAMES[v]}).
    expect(Object.keys(priority).sort()).toEqual(['PRIORITIES', 'URGENT_FROM', 'effectivePriority', 'priorityLabel', 'priorityText', 'statusText'])
  })

  it("is named in Help's example messages as the app names it", () => {
    // "> Priority 4 · Tags: …": the walk-through found the number alone on
    // 21 cards, where the app says "Priority 4 High" (priorityLabel).
    const found: string[] = []
    for (const file of readdirSync(join(ROOT, 'docs/help')).filter((f) => f.endsWith('.md'))) {
      readFileSync(join(ROOT, 'docs/help', file), 'utf8')
        .split('\n')
        .forEach((line, i) => {
          const m = /^> (Priority [1-5]\b[^·]*?)\s*(·|$)/.exec(line)
          if (m && m[1] !== priorityLabel(Number(m[1].slice(9, 10)))) found.push(`docs/help/${file}:${i + 1}: "${m[1]}", the app says "${priorityLabel(Number(m[1].slice(9, 10)))}"`)
        })
    }
    expect(found).toEqual([])
  })

  it('is shown by the app only through lib/priority.ts', () => {
    const found: string[] = []
    for (const file of sources(SRC)) {
      const rel = relative(ROOT, file)
      // The Wazuh script, word for word (Python's min() and max()).
      if (rel === 'web/src/lib/priority.ts' || rel === 'web/src/topic/wazuhScript.ts') continue
      for (const { text, at } of textsOf(file)) {
        for (const why of otherForms(text)) found.push(`${rel}:${at}: ${why} in ${JSON.stringify(text.trim().slice(0, 80))}`)
        const exact = text.trim()
        if (NAMES.includes(exact) && !NAME_ELSEWHERE.some((n) => n.file === rel && n.text === exact)) found.push(`${rel}:${at}: the name ${JSON.stringify(exact)} written out: use priorityText()`)
        if (ONE_FORM.test(text)) found.push(`${rel}:${at}: ${JSON.stringify(text.trim().slice(0, 80))} written out: use priorityText()`)
        ONE_FORM.lastIndex = 0
      }
    }
    expect(found).toEqual([])
  })

  it('is written the same way in Help', () => {
    const found = helpProse().flatMap(({ where, text }) => otherForms(text).map((why) => `${where}: ${why} in ${JSON.stringify(text.slice(0, 120))}`))
    expect(found).toEqual([])
  })

  it('finds the forms the walk-through found', () => {
    for (const s of ['1 · everything', '3 · Default', '5, urgent', '1 (min)', 'high (4) and the rest normal (3)', '4 high and urgent', '4 Urgent'])
      expect(otherForms(s), s).not.toEqual([])
    for (const s of ['4 High', 'from **1 Min** to **5 Urgent**', 'after 2 h 5 min', 'at priority 3', 'the default, 3', '1 to 5, or ``, ``'])
      expect(otherForms(s), s).toEqual([])
  })
})

// ---- Links into Help ------------------------------------------------------

const OWN = ['web/src/components/LearnMore.tsx', 'web/src/components/HelpEntry.tsx']
/** Help's own pages: the index, the pages, search and the footer link within Help. */
const inHelp = (rel: string) => rel === 'web/src/routes/Help.tsx' || rel.startsWith('web/src/help/')

const attr = (el: Node, name: string) =>
  ((el.openingElement as Node).attributes as Node[]).find((a) => a.type === 'JSXAttribute' && (a.name as Node).name === name) as Node | undefined
const elName = (el: Node) => {
  const n = (el.openingElement as Node).name as Node
  return n.type === 'JSXIdentifier' ? String(n.name) : ''
}

/** Whether an attribute's value is an address in Help: '/help/…', `/help/…`, helpHref(…). */
function toHelp(a: Node | undefined): boolean {
  const v = a?.value as Node | undefined
  if (!v) return false
  const e = v.type === 'JSXExpressionContainer' ? (v.expression as Node) : v
  if (e.type === 'Literal') return typeof e.value === 'string' && e.value.startsWith('/help/')
  if (e.type === 'TemplateLiteral') return String(((e.quasis as Node[])[0].value as { cooked: string }).cooked).startsWith('/help/')
  if (e.type === 'CallExpression') return (e.callee as Node).type === 'Identifier' && ['helpHref', 'helpTarget'].includes(String((e.callee as Node).name))
  return false
}

function helpLinks(): string[] {
  const found: string[] = []
  for (const file of sources(SRC).filter((f) => f.endsWith('.tsx'))) {
    const rel = relative(ROOT, file)
    if (OWN.includes(rel) || inHelp(rel)) continue
    const src = readFileSync(file, 'utf8')
    const line = (pos: number) => src.slice(0, pos).split('\n').length
    const walk = (n: unknown) => {
      if (!n || typeof n !== 'object') return
      if (Array.isArray(n)) return n.forEach(walk)
      const node = n as Node
      if (node.type === 'JSXElement') {
        const name = elName(node)
        const kids = ((node.children as Node[]) ?? []).filter((c) => c.type !== 'JSXText' || String(c.value).trim())
        if ((name === 'LearnMore' || name === 'HelpEntry') && kids.length) found.push(`${rel}:${line(node.start)}: <${name}> with text of its own: it says "Learn more"`)
        if (['Link', 'NavLink', 'a'].includes(name) && (toHelp(attr(node, 'to')) || toHelp(attr(node, 'href'))))
          found.push(`${rel}:${line(node.start)}: a <${name}> into Help: use <LearnMore page= heading=> after the sentence it explains`)
        // An address in a variable is not seen above; the old form's words are.
        const words = kids.map((c) => (c.type === 'JSXText' ? String(c.value) : '')).join('')
        if (['Link', 'NavLink', 'a'].includes(name) && /\bin Help\b/.test(words)) found.push(`${rel}:${line(node.start)}: "${words.trim()}": a link into Help says "Learn more"`)
        const cls = attr(node, 'className')?.value as Node | undefined
        if (cls?.type === 'Literal' && String(cls.value).split(/\s+/).includes('learn-more')) found.push(`${rel}:${line(node.start)}: a "learn-more" made by hand: use LearnMore or HelpEntry`)
      }
      for (const [k, v] of Object.entries(node)) if (k !== 'type' && k !== 'start' && k !== 'end') walk(v)
    }
    walk(parseAst(src, { lang: 'tsx' }))
  }
  return found
}

describe('a link into Help', () => {
  it('reads "Learn more", whoever makes it', () => {
    const html = renderToStaticMarkup(h(MemoryRouter, null, h(LearnMore, { page: 'topics', heading: 'muting' }), h(HelpEntry, { to: '/help/tokens' })))
    expect([...html.matchAll(/<a [^>]*>([^<]*)<\/a>/g)].map((m) => m[1])).toEqual(['Learn more', 'Learn more'])
    expect(renderToStaticMarkup(h(MemoryRouter, null, h(HelpEntry, { to: undefined })))).toBe('')
  })

  it('is made by LearnMore or HelpEntry everywhere in the app, with no text of its own', () => {
    expect(helpLinks()).toEqual([])
  })
})

// ---- The rest of the walk-through ---------------------------------------------

/** What the app and Help said, and what they say now. */
const RETIRED: { old: string; now: string }[] = [
  { old: 'Save attachments', now: 'Save, as on every page with one form' },
  { old: 'Save limits', now: 'Save' },
  { old: 'Load images from other sites', now: 'Load pictures from other sites, as its page is called' },
  { old: 'made in a sign-in', now: 'made in the app' },
  { old: '<span>On</span>', now: 'On at first, as the events tables in Help say' },
  { old: '>This server’s<', now: 'This server’s templates' },
  { old: 'Test again', now: 'Check again, as every check of setup and Diagnostics says it' },
  // Diagnostics' button, as setup's steps 3 and 4 say it; cmd/skirl/wording_test.go holds the server's findings to it.
  { old: 'Run checks again', now: 'Check again, as setup says it' },
]

describe('the words the walk-through found', () => {
  it('say each thing one way', () => {
    const files = [...sources(SRC), ...readdirSync(HELP).map((f) => join(HELP, f))]
    const found: string[] = []
    for (const file of files) {
      const text = readFileSync(file, 'utf8').replace(/>\s+/g, '>').replace(/\s+</g, '<')
      for (const r of RETIRED) if (text.includes(r.old)) found.push(`${relative(ROOT, file)}: "${r.old}", now ${r.now}`)
    }
    expect(found).toEqual([])
  })

  it('name who is signed in once, with the role in words', () => {
    const say = (u: { username: string; display_name: string; role: 'admin' | 'member' }) => renderToStaticMarkup(h(SignedInAs, { user: u })).replace(/<[^>]+>/g, '')
    expect(say({ username: 'admin', display_name: '', role: 'admin' })).toBe('Signed in as admin, an admin')
    expect(say({ username: 'ann', display_name: 'Ann', role: 'member' })).toBe('Signed in as Ann (ann)')
  })
})
