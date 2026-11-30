// SPDX-License-Identifier: AGPL-3.0-only

import type { Template, TemplateParts } from '../api/templates.ts'
import { priorityText } from '../lib/priority.ts'

// A template built by clicking on a real message (docs/specs/T1b.md,
// section 2): the values picked from the body become the parts, each read
// so that a message missing one still renders; every part not picked is
// the generic template's (auto). The result is an ordinary saved template,
// commented so it reads as a worked example.

/** Where a value is in the body: keys, and indexes into lists. */
export type Path = (string | number)[]

export type Picks = {
  title?: Path
  /** In the order picked, each with an optional label. */
  message: { path: Path; label: string }[]
  /** Each value seen at the path, as text, and the level 1–5 it means (0: the default). */
  priority?: { path: Path; levels: Record<string, number> }
  tags: Path[]
  link?: Path
}

export const NO_PICKS: Picks = { message: [], tags: [] }

/** a.b[0].c, as people read it. */
export function pathText(p: Path): string {
  return p.map((s, i) => (typeof s === 'number' ? `[${s}]` : i === 0 ? s : `.${s}`)).join('')
}

/** A path as the generic template names it ("data.title"). */
export function pathOf(from: string | undefined): Path | undefined {
  return from ? from.split('.') : undefined
}

export const samePath = (a: Path | undefined, b: Path | undefined) => !!a && !!b && a.length === b.length && a.every((s, i) => s === b[i])

/** The value at a path, or undefined. */
export function valueAt(body: unknown, p: Path): unknown {
  let v: unknown = body
  for (const s of p) {
    if (typeof s === 'number') {
      if (!Array.isArray(v)) return undefined
      v = v[s]
    } else {
      if (v === null || typeof v !== 'object' || Array.isArray(v)) return undefined
      v = (v as Record<string, unknown>)[s]
    }
  }
  return v
}

/** A value as the template compares it (toString): numbers, true, false; null and objects are not plain. */
export function plainText(v: unknown): string | undefined {
  if (typeof v === 'string') return v
  if (typeof v === 'number' || typeof v === 'boolean') return String(v)
  return undefined
}

/** The distinct plain values at a path across bodies, in the order seen. */
export function valuesSeen(bodies: unknown[], p: Path): string[] {
  const out: string[] = []
  for (const b of bodies) {
    const t = plainText(valueAt(b, p))
    if (t !== undefined && !out.includes(t)) out.push(t)
  }
  return out
}

/** A key as template text: .name, or (index . "x-y") for one that is not an identifier. */
function field(key: string): string {
  return /^[A-Za-z_][A-Za-z0-9_]*$/.test(key) ? `.${key}` : `(index . ${quote(key)})`
}

/** A Go template string literal. */
function quote(s: string): string {
  return JSON.stringify(s)
}

/**
 * Reads a path safely: each step inside {{ with }}, so a missing or null
 * one (or a list too short) prints nothing instead of failing. inner is
 * the template run with the dot at the parent of the last step, given
 * the last step's expression.
 */
export function read(p: Path, inner: (leaf: string) => string): string {
  if (p.length === 0) return inner('.')
  let open = ''
  let close = ''
  const step = (s: string | number) => (typeof s === 'number' ? `(index . ${s})` : field(s))
  const guard = (s: string | number) => (typeof s === 'number' ? `{{ if gt (len .) ${s} }}` : '')
  for (const s of p.slice(0, -1)) {
    const g = guard(s)
    open += `${g}{{ with ${step(s)} }}`
    close = `{{ end }}${g ? '{{ end }}' : ''}` + close
  }
  const last = p[p.length - 1]
  const g = guard(last)
  return `${open}${g}${inner(step(last))}${g ? '{{ end }}' : ''}${close}`
}

/** A label people typed, safe inside template text. */
export function cleanLabel(s: string): string {
  return s.replace(/[{}\\]/g, '').trim()
}

const AUTO = (part: string) => `{{ auto ${quote(part)} }}`

/** Trims the space before (left) or after (right) an action, as {{- and -}} do. */
const left = (t: string) => t.replace(/^\{\{ /, '{{- ')
const right = (t: string) => t.replace(/ \}\}$/, ' -}}')

/** A comment for a part; a key holding the closing star-slash cannot end it early. */
const comment = (text: string) => `{{- /* ${text.replace(/\*\//g, '* /')} */ -}}`

/** Prints the value at a path, if it is there and not empty. */
const show = (p: Path, before = '', after = '') => read(p, (l) => `{{ with ${l} }}${before}{{ . }}${after}{{ end }}`)

/** The template's parts for the picks: each part not picked is the generic template's. */
export function buildParts(p: Picks): TemplateParts {
  return {
    title: p.title ? `${comment(`The title: ${pathText(p.title)} in the message.`)}\n${left(show(p.title))}` : AUTO('title'),
    message:
      p.message.length > 0
        ? [
            comment('The message: each value picked, one a line; one missing from a message is left out.'),
            ...p.message.map((m) => {
              const label = cleanLabel(m.label)
              return right(left(show(m.path, label ? `${label}: ` : '', '\\n')))
            }),
          ].join('\n')
        : AUTO('message'),
    priority: p.priority ? priorityPart(p.priority) : AUTO('priority'),
    tags:
      p.tags.length > 0
        ? [comment(`The tags: ${p.tags.map(pathText).join(', ')}.`), ...p.tags.map((t) => right(left(show(t, '', ',')))) ].join('\n')
        : AUTO('tags'),
    click: p.link ? `${comment(`The link: ${pathText(p.link)}.`)}\n${left(show(p.link))}` : AUTO('link'),
    sequence_id: AUTO('sequence_id'),
    event: null,
    actions: [],
    events: [],
    reply: '',
  }
}

function priorityPart(pr: { path: Path; levels: Record<string, number> }): string {
  const known = Object.entries(pr.levels).filter(([, lvl]) => lvl >= 1 && lvl <= 5)
  const head = comment(`The priority, from ${pathText(pr.path)}: each value seen and the level it means; any other value, ${priorityText(3)}.`)
  if (known.length === 0) return head
  const cases = known.map(([v, lvl], i) => `${i === 0 ? '{{ if' : '{{ else if'} eq $v ${quote(v)} }}${lvl}`).join('') + '{{ end }}'
  return `${head}\n${left(read(pr.path, (l) => `{{ $v := toString ${l} }}${cases}`))}`
}

/** A template already there, as Admin → Templates lists it. */
export type Existing = Pick<Template, 'name' | 'builtin' | 'custom' | 'replaces' | 'aliases'>

/**
 * What saving under a name would replace (docs/specs/T3.md, D11): a
 * built-in, a template saved here, or nothing. Another name for a built-in
 * (auto, forgejo) cannot be a template's name at all.
 */
export type Replacing = { kind: 'builtin'; name: string } | { kind: 'saved'; name: string; ofBuiltin: boolean } | { kind: 'alias'; name: string; of: string }

export function replacing(name: string, existing: Existing[]): Replacing | null {
  const saved = existing.find((t) => t.custom && t.name === name)
  if (saved) return { kind: 'saved', name, ofBuiltin: !!saved.replaces }
  if (existing.some((t) => t.builtin && t.name === name)) return { kind: 'builtin', name }
  const of = existing.find((t) => t.builtin && t.aliases?.includes(name))
  return of ? { kind: 'alias', name, of: of.name } : null
}

/** What the page says before saving over a template, or why it cannot. */
export function replacingText(r: Replacing): string {
  switch (r.kind) {
    case 'builtin':
      return `${r.name} is a built-in template. Saving replaces it for every sender whose address says ?template=${r.name}. Deleting yours later in Admin → Templates brings the built-in back.`
    case 'saved':
      return r.ofBuiltin
        ? `This server already has its own ${r.name}, in place of the built-in. Saving replaces that one, and what it says now is lost.`
        : `A template saved here is already called ${r.name}. Saving replaces it for every sender that uses it, and what it says now is lost.`
    case 'alias':
      return `${r.name} is another name for the built-in ${r.of}, so a template cannot have it. Pick another name, or ${r.of} to replace that template.`
  }
}
