// SPDX-License-Identifier: AGPL-3.0-only

import type { Piece } from '../lib/highlight.ts'
import { slug } from '../lib/slug.ts'
import { withoutComments } from './comments.ts'
import type { HelpPage } from './pages.ts'

// Searching Help (docs/specs/T2.md, section 3), in the browser: every
// page's titles, headings and text, nothing asked of the server. A page is
// cut into sections, one per heading; a section matches when each word of
// the query starts a word somewhere in it (its page's title, its heading or
// its text: "rate limit" finds "Rate limits", "restart" finds "restarted").
// A result is the page, the heading and the line that matches best, and
// opens at that heading. Code and tables are searched too, but the line
// shown is always words: a sentence, or one cell of a table row, never a
// line of code or a row's cells run together. A line shown starts where a
// sentence does, or where its list item, quote or cell does: a paragraph
// that goes on with the sentence before a command ("…, with your folder's
// path:", the command, "and restart Skirl, …") is shown with that
// sentence's start (lead).

/**
 * A line of a section: prose (a paragraph, a list item, a quote; lead: the
 * start of the sentence a paragraph goes on with, from before the code
 * between them), a table row with its cells apart (head: the table's
 * header), or a line of code.
 */
export type HelpLine = { text: string; kind: 'prose'; lead?: string } | { text: string; kind: 'row'; cells: string[]; head: boolean } | { text: string; kind: 'code' }

/** A section of a page: under one heading, up to the next. */
export type HelpSection = { page: HelpPage; title: string; heading: string; anchor: string; lines: HelpLine[] }

export type HelpResult = { page: HelpPage; title: string; heading: string; anchor: string; line: string }

/** A table row's cells, each as it reads; none for a table's rule. */
export function cellsOf(line: string): string[] {
  const s = line.trim()
  if (/^\|?\s*:?-{3,}/.test(s)) return []
  return s
    .replace(/^\||\|$/g, '')
    .split('|')
    .map(plain)
    .filter(Boolean)
}

/** A line of Markdown as it reads: no emphasis, links as their text, a table row's cells apart. */
export function plain(line: string): string {
  let s = line.trim()
  if (s.startsWith('|')) s = cellsOf(s).join(' · ')
  return s
    .replace(/^>\s?/, '')
    .replace(/^(?:[-*+]|\d+\.)\s+/, '')
    .replace(/!?\[([^\]]*)\]\([^)]*\)/g, '$1')
    .replace(/\*\*|__|`/g, '')
    .replace(/(^|\s)\*([^*\s][^*]*)\*/g, '$1$2')
    .trim()
}

type Prose = { text: string; lead?: string }

/** A line of prose as a result shows it: from the start of its sentence, which may be before a block of code. */
export function shownLine(l: Prose): string {
  return l.lead ? `${l.lead} … ${l.text}` : l.text
}

/**
 * Where the last sentence of a line of prose starts, as a lead: after the
 * last . ! or ? that a capital or a digit follows; failing that, where the
 * line's own sentence starts.
 */
function lastSentence(l: Prose): string {
  const at = [...l.text.matchAll(/[.!?]["”’)]*\s+(?=[\p{Lu}\p{N}"“(])/gu)].at(-1)
  return at ? l.text.slice(at.index + at[0].length) : shownLine(l)
}

/** The sections of a help page, with GitHub's anchors (repeats numbered as anchorsOf does). */
export function sectionsOf(page: HelpPage, title: string, markdown: string): HelpSection[] {
  const out: HelpSection[] = []
  const count = new Map<string, number>()
  let cur: HelpSection = { page, title, heading: title, anchor: '', lines: [] }
  let fenced = false
  let inTable = false
  // The line of prose just before a block of code, and whether that block
  // has just ended: a paragraph after it that starts with a small letter
  // (not code, a list item or a quote) goes on with that line's sentence.
  let intro: Prose | undefined
  let afterCode = false
  for (const raw of withoutComments(markdown).split('\n')) {
    const t = raw.trim()
    const head = !inTable
    inTable = !fenced && t.startsWith('|')
    if (t.startsWith('```') || t.startsWith('~~~')) {
      fenced = !fenced
      afterCode = !fenced && !!intro
      continue
    }
    const goesOn = !fenced && afterCode && intro && /^\p{Ll}/u.test(t) ? intro : undefined
    if (!fenced && t) [intro, afterCode] = [undefined, false]
    const h = fenced ? null : /^(#{1,6})\s+(.*?)\s*#*\s*$/.exec(raw)
    if (h) {
      const text = plain(h[2])
      const s = slug(h[2].replace(/`/g, ''))
      const n = count.get(s) ?? 0
      count.set(s, n + 1)
      if (h[1].length === 1) {
        cur.heading = text || title
        continue
      }
      out.push(cur)
      cur = { page, title, heading: text, anchor: n > 0 ? `${s}-${n}` : s, lines: [] }
      continue
    }
    if (fenced) {
      if (t) cur.lines.push({ text: t, kind: 'code' })
      continue
    }
    if (t.startsWith('|')) {
      const cells = cellsOf(t)
      if (cells.length > 0) cur.lines.push({ text: cells.join(' · '), kind: 'row', cells, head })
      continue
    }
    const line = plain(raw)
    if (!line) continue
    const l: Extract<HelpLine, { kind: 'prose' }> = { text: line, kind: 'prose', ...(goesOn ? { lead: lastSentence(goesOn) } : {}) }
    cur.lines.push(l)
    intro = l
  }
  out.push(cur)
  return out
}

const LETTER = /[\p{L}\p{N}]/u

function fold(s: string): string {
  return s.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase()
}

type Token = { start: number; end: number; folded: string }

function tokens(chars: string[]): Token[] {
  const out: Token[] = []
  let cur: Token | null = null
  chars.forEach((ch, i) => {
    if (LETTER.test(ch)) {
      if (!cur) cur = { start: i, end: i, folded: '' }
      cur.folded += fold(ch)
      cur.end = i + 1
    } else if (cur) {
      out.push(cur)
      cur = null
    }
  })
  if (cur) out.push(cur)
  return out
}

/** The words of a query, each as its tokens ("pve-01" is pve, 01). */
export function queryWords(q: string): string[][] {
  return q
    .split(/\s+/)
    .map((w) => tokens(Array.from(w)).map((t) => t.folded))
    .filter((w) => w.length > 0)
}

/** Where a word starts a run of the text's tokens: its tokens in order, the last one a prefix. */
function find(toks: Token[], word: string[]): { from: number; to: number }[] {
  const out: { from: number; to: number }[] = []
  for (let i = 0; i + word.length <= toks.length; i++) {
    let ok = true
    for (let j = 0; j < word.length && ok; j++) {
      const have = toks[i + j].folded
      ok = j === word.length - 1 ? have.startsWith(word[j]) : have === word[j]
    }
    if (ok) out.push({ from: i, to: i + word.length - 1 })
  }
  return out
}

function has(text: string, word: string[]): boolean {
  return find(tokens(Array.from(text)), word).length > 0
}

/** The text in pieces, the query's words marked: rendered with <mark>, never as HTML. */
export function marks(text: string, words: string[][]): Piece[] {
  const chars = Array.from(text)
  const toks = tokens(chars)
  const marked = new Array<boolean>(chars.length).fill(false)
  for (const w of words) {
    for (const { from, to } of find(toks, w)) {
      const last = toks[to]
      // Only as much of the last token as the word covers.
      let end = last.start
      for (let len = 0; end < last.end && len < w[w.length - 1].length; end++) len += fold(chars[end]).length
      for (let k = toks[from].start; k < end; k++) marked[k] = true
    }
  }
  const out: Piece[] = []
  chars.forEach((ch, i) => {
    const prev = out[out.length - 1]
    if (prev && prev.mark === marked[i]) prev.text += ch
    else out.push({ text: ch, mark: marked[i] })
  })
  return out
}

/** How many of the words a text holds. */
function holds(text: string, words: string[][]): number {
  return words.filter((w) => has(text, w)).length
}

/**
 * The line a result shows: the sentence, or the one cell of a table row,
 * that holds the most of the words, a sentence before a cell when they hold
 * as many; never a line of code. When none holds any (the words are in the
 * heading, or only in code), the section's first sentence; failing that,
 * the widest cell of its table's first row under the header; '' when it
 * has neither. A table's header is searched, never shown. A sentence is
 * shown from its start, which may be before a block of code (shownLine).
 */
export function excerpt(lines: HelpLine[], words: string[][]): string {
  let best = ''
  let score = 0
  for (const l of lines) {
    const texts = l.kind === 'prose' ? [l.text] : l.kind === 'row' && !l.head ? l.cells : []
    for (const t of texts) {
      // Twice the words a text holds, and one more for a sentence.
      const n = holds(t, words) * 2 + (l.kind === 'prose' ? 1 : 0)
      if (n > score && n > 1) [best, score] = [l.kind === 'prose' ? shownLine(l) : t, n]
    }
  }
  if (best) return best
  const first = lines.find((l) => l.kind === 'prose')
  if (first) return shownLine(first)
  const row = lines.find((l) => l.kind === 'row' && !l.head)
  return row?.kind === 'row' ? row.cells.reduce((a, b) => (b.length > a.length ? b : a), '') : ''
}

/**
 * The sections a query finds, best first: every word in the heading, then
 * in the page's title, then the most lines that hold every word; the line
 * shown is excerpt's (the heading when there is none). At most limit.
 */
export function searchHelp(sections: HelpSection[], q: string, limit = 40): HelpResult[] {
  const words = queryWords(q)
  if (words.length === 0) return []
  const scored: { r: HelpResult; score: number; order: number }[] = []
  sections.forEach((s, order) => {
    const inHeading = words.filter((w) => has(s.heading, w)).length
    const inTitle = words.filter((w) => has(s.title, w)).length
    let bestCount = 0
    let full = 0
    const found = new Set<number>()
    for (const { text } of s.lines) {
      const n = words.reduce((acc, w, i) => {
        if (!has(text, w)) return acc
        found.add(i)
        return acc + 1
      }, 0)
      if (n === words.length) full++
      if (n > bestCount) bestCount = n
    }
    words.forEach((w, i) => {
      if (has(s.heading, w) || has(s.title, w)) found.add(i)
    })
    if (found.size < words.length) return
    const score = (inHeading === words.length ? 1000 : 0) + (inTitle === words.length ? 500 : 0) + Math.min(full, 20) * 10 + inHeading * 5 + bestCount
    scored.push({ r: { page: s.page, title: s.title, heading: s.heading, anchor: s.anchor, line: excerpt(s.lines, words) || s.heading }, score, order })
  })
  scored.sort((a, b) => b.score - a.score || a.order - b.order)
  return scored.slice(0, limit).map((x) => x.r)
}
