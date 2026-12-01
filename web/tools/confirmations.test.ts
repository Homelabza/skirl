// SPDX-License-Identifier: AGPL-3.0-only

// Every destructive confirmation has a way back (the RC1 last pass, item
// 9: a template's Delete asked "Delete for good" and nothing else). The app
// draws the button that does what cannot be undone as danger (.btn-danger).
// Here, in the source: every danger button in web/src has a way back
// beside it, in the same group of elements (its parent, or the fragment it
// is shown in): a button or a dialog's Close that reads Cancel, the app's
// one word for it (docs/specs/P1.md, section 1, decision 2; it had five:
// Cancel, Keep, Keep it, "Keep it, pick another name" and Keep them all).
// That covers the questions a press alone does not bring up, which the
// layout test's walk (e2e/confirmChecks.ts) cannot reach: a proxy save
// that would sign people out, a template name already taken, the tokens
// made before a password change. The walk presses them all on every
// route, holds the way back to Cancel too, and to sending nothing and
// leaving the page as it was.

import { readdirSync, readFileSync, statSync } from 'node:fs'
import { join, relative } from 'node:path'
import { parseAst } from 'vite'
import { describe, expect, it } from 'vitest'

const ROOT = new URL('../..', import.meta.url).pathname
const SRC = join(ROOT, 'web/src')

/**
 * Words that offer a way back, whatever they say, so that one that is not
 * Cancel is found and refused, not missed.
 */
const WAY_BACK = /^(Cancel|Keep\b.*|Back|Close|Stay\b.*|No\b.*|Leave it\b.*|Don’t\b.*)$/

/**
 * Where the way back may be other than Cancel, and why: only where Cancel
 * would be ambiguous because the action itself is a cancellation (decision
 * 2). None: no danger button in the app cancels something. (A scheduled
 * message's Cancel acts at once, and is not drawn as danger.)
 */
const NOT_CANCEL: { file: string; words: string; wayBack: string; why: string }[] = []

/** Danger buttons with nothing to cancel, and why: shown from the start and off until armed (the walk checks they are off). */
const STANDING: { file: string; words: string; why: string }[] = [
  { file: 'web/src/topic/SettingsTab.tsx', words: 'Delete topic', why: 'the topic’s Delete section: off until its name is typed; nothing was begun, so nothing to cancel' },
]

type Node = { type: string; start: number; end: number; [key: string]: unknown }
type Danger = { file: string; where: string; words: string; wayBack: string | null; disabled: boolean }

function sources(dir: string): string[] {
  return readdirSync(dir).flatMap((name) => {
    const p = join(dir, name)
    if (statSync(p).isDirectory()) return sources(p)
    return name.endsWith('.tsx') && !name.endsWith('.test.tsx') ? [p] : []
  })
}

const elementName = (n: Node): string => {
  const name = (n.openingElement as { name: Node }).name
  if (name.type === 'JSXMemberExpression') return `${(name.object as { name: string }).name}.${(name.property as { name: string }).name}`
  return String((name as unknown as { name: string }).name)
}

/** The strings in an expression ("Deleting…", "Delete topic"). */
const literals = (n: unknown): string[] => {
  if (!n || typeof n !== 'object') return []
  if (Array.isArray(n)) return n.flatMap(literals)
  const node = n as Node
  if (node.type === 'Literal' && typeof node.value === 'string') return [node.value]
  if (node.type === 'TemplateLiteral') return [(node.quasis as Node[]).map((q) => (q.value as { cooked: string }).cooked).join('X')]
  return Object.entries(node).flatMap(([k, v]) => (k === 'type' ? [] : literals(v)))
}

/** The element's own words: its text children, an expression as the strings in it (else X). */
const wordsOf = (n: Node): string =>
  ((n.children as Node[]) ?? [])
    .map((c) => (c.type === 'JSXText' ? String(c.value) : c.type === 'JSXElement' ? wordsOf(c) : literals(c).join(' / ') || 'X'))
    .join('')
    .replace(/\s+/g, ' ')
    .trim()

/** Every JSX element, with the elements and fragments it is in. */
function* elements(n: unknown, parents: Node[] = []): Generator<{ node: Node; parents: Node[] }> {
  if (!n || typeof n !== 'object') return
  if (Array.isArray(n)) {
    for (const c of n) yield* elements(c, parents)
    return
  }
  const node = n as Node
  if (node.type === 'JSXElement') yield { node, parents }
  const next = node.type === 'JSXElement' || node.type === 'JSXFragment' ? [...parents, node] : parents
  for (const [k, v] of Object.entries(node)) if (k !== 'type' && k !== 'start' && k !== 'end') yield* elements(v, next)
}

/** Every danger button in the app's source, and the way back beside it, if any. */
function dangerButtons(): Danger[] {
  const out: Danger[] = []
  for (const file of sources(SRC)) {
    const src = readFileSync(file, 'utf8')
    if (!src.includes('btn-danger')) continue
    const rel = relative(ROOT, file)
    const ast = parseAst(src, { lang: 'tsx' }) as unknown as Node
    for (const { node, parents } of elements(ast)) {
      const attrs = (node.openingElement as { attributes: Node[] }).attributes
      const attr = (name: string) => attrs.find((a) => a.type === 'JSXAttribute' && (a.name as { name: string }).name === name)
      const cls = attr('className')?.value as Node | undefined
      if (!cls || !src.slice(cls.start, cls.end).includes('btn-danger')) continue
      // Its group: the element or fragment it is shown in.
      const group = parents[parents.length - 1]
      let wayBack: string | null = null
      for (const { node: other } of elements(group)) {
        if (other === node || !/(^button$|\.Close$)/.test(elementName(other))) continue
        const w = wordsOf(other)
        if (WAY_BACK.test(w)) wayBack = w
      }
      out.push({ file: rel, where: `${rel}:${src.slice(0, node.start).split('\n').length}`, words: wordsOf(node), wayBack, disabled: !!attr('disabled') })
    }
  }
  return out
}

describe('a destructive confirmation', () => {
  const found = dangerButtons()
  const standing = (d: Danger) => STANDING.find((s) => s.file === d.file && d.words.includes(s.words))

  it('is found: every danger button in the source', () => {
    // A template's, a person's, a message's and a topic's Delete; Revoke
    // (Settings and Admin → Tokens, the tokens before a new password);
    // Replace (a template name taken); a proxy save that signs people out.
    expect(found.length).toBeGreaterThanOrEqual(9)
  })

  it('has a way back beside it, and it reads Cancel', () => {
    const without = found.filter((d) => !d.wayBack && !standing(d)).map((d) => `${d.where}: "${d.words}" has no Cancel beside it`)
    expect(without).toEqual([])
    const named = found
      .filter((d) => d.wayBack && d.wayBack !== 'Cancel' && !NOT_CANCEL.some((n) => n.file === d.file && d.words.includes(n.words) && n.wayBack === d.wayBack))
      .map((d) => `${d.where}: "${d.words}" has "${d.wayBack}" beside it, not Cancel`)
    expect(named).toEqual([])
  })

  it('finds a way back that is not Cancel', () => {
    for (const w of ['Keep', 'Keep it', 'Keep it, pick another name', 'Keep them all', 'Back', 'Stay and save', 'No, keep it']) expect(WAY_BACK.test(w), w).toBe(true)
    for (const w of ['Delete for good', 'Revoke now', 'Replace them', 'Send a test']) expect(WAY_BACK.test(w), w).toBe(false)
  })

  it('without one, only where nothing was begun: shown from the start and off until armed', () => {
    for (const d of found.filter((x) => !x.wayBack)) expect(d.disabled, `${d.where}: "${d.words}" (${standing(d)?.why ?? 'not listed'})`).toBe(true)
    // Each listed is still there, still without one.
    for (const s of STANDING) expect(found.filter((d) => standing(d) === s && !d.wayBack).length, `${s.file}: ${s.words}`).toBe(1)
  })
})
