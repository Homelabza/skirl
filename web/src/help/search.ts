// SPDX-License-Identifier: AGPL-3.0-only

import type { Piece } from '../lib/highlight.ts'
import { slug } from '../lib/slug.ts'
import type { HelpPage } from './pages.ts'

// Searching Help (docs/specs/T2.md, section 3), in the browser: every
// page's titles, headings and text, nothing asked of the server. A page is
// cut into sections, one per heading; a section matches when each word of
// the query starts a word somewhere in it (its page's title, its heading or
// its text: "rate limit" finds "Rate limits", "restart" finds "restarted").
// A result is the page, the heading and the line that matches best, and
// opens at that heading.

/** A section of a page: under one heading, up to the next. */
export type HelpSection = { page: HelpPage; title: string; heading: string; anchor: string; lines: string[] }

export type HelpResult = { page: HelpPage; title: string; heading: string; anchor: string; line: string }

/** A line of Markdown as it reads: no emphasis, links as their text, a table row's cells apart. */
export function plain(line: string): string {
  let s = line.trim()
  if (/^\|?\s*:?-{3,}/.test(s)) return '' // a table's rule
  if (s.startsWith('|')) s = s.replace(/^\||\|$/g, '').split('|').map((c) => c.trim()).filter(Boolean).join(' · ')
  return s
    .replace(/^>\s?/, '')
    .replace(/^(?:[-*+]|\d+\.)\s+/, '')
    .replace(/!?\[([^\]]*)\]\([^)]*\)/g, '$1')
    .replace(/\*\*|__|`/g, '')
    .replace(/(^|\s)\*([^*\s][^*]*)\*/g, '$1$2')
    .trim()
}

/** The sections of a help page, with GitHub's anchors (repeats numbered as anchorsOf does). */
export function sectionsOf(page: HelpPage, title: string, markdown: string): HelpSection[] {
  const out: HelpSection[] = []
  const count = new Map<string, number>()
  let cur: HelpSection = { page, title, heading: title, anchor: '', lines: [] }
  let fenced = false
  for (const raw of markdown.replace(/<!--[\s\S]*?-->/g, '').split('\n')) {
    const t = raw.trim()
    if (t.startsWith('```') || t.startsWith('~~~')) {
      fenced = !fenced
      continue
    }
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
    const line = fenced ? t : plain(raw)
    if (line) cur.lines.push(line)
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

/**
 * The sections a query finds, best first: every word in the heading, then
 * in the page's title, then the most lines that hold every word; the line
 * shown is the one that holds the most of the words (the heading when none
 * does). At most limit.
 */
export function searchHelp(sections: HelpSection[], q: string, limit = 40): HelpResult[] {
  const words = queryWords(q)
  if (words.length === 0) return []
  const scored: { r: HelpResult; score: number; order: number }[] = []
  sections.forEach((s, order) => {
    const inHeading = words.filter((w) => has(s.heading, w)).length
    const inTitle = words.filter((w) => has(s.title, w)).length
    let best = ''
    let bestCount = 0
    let full = 0
    const found = new Set<number>()
    for (const line of s.lines) {
      const n = words.reduce((acc, w, i) => {
        if (!has(line, w)) return acc
        found.add(i)
        return acc + 1
      }, 0)
      if (n === words.length) full++
      if (n > bestCount) {
        best = line
        bestCount = n
      }
    }
    words.forEach((w, i) => {
      if (has(s.heading, w) || has(s.title, w)) found.add(i)
    })
    if (found.size < words.length) return
    const score = (inHeading === words.length ? 1000 : 0) + (inTitle === words.length ? 500 : 0) + Math.min(full, 20) * 10 + inHeading * 5 + bestCount
    scored.push({ r: { page: s.page, title: s.title, heading: s.heading, anchor: s.anchor, line: best || s.heading }, score, order })
  })
  scored.sort((a, b) => b.score - a.score || a.order - b.order)
  return scored.slice(0, limit).map((x) => x.r)
}
