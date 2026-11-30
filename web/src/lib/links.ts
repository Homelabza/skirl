// SPDX-License-Identifier: AGPL-3.0-only

// Which URLs a publisher may turn into links (docs/specs/M3.md, section 8).
// Everything else stays text. Parsing with URL first means case tricks,
// leading spaces and embedded tabs ("Java\tScript:") cannot slip through:
// the parser normalises them before the scheme is checked.

const ALLOWED = new Set(['http:', 'https:', 'mailto:', 'tel:', 'geo:'])

/** The URL, normalised, if it may become a link; null otherwise. */
export function safeUrl(raw: string | undefined | null): string | null {
  if (!raw) return null
  let u: URL
  try {
    u = new URL(raw.trim())
  } catch {
    return null
  }
  if (!ALLOWED.has(u.protocol)) return null
  if ((u.protocol === 'http:' || u.protocol === 'https:') && !u.hostname) return null
  return u.href
}

/** http and https links leave the app: new tab, no opener, no referrer. */
export function opensNewTab(href: string): boolean {
  return href.startsWith('http:') || href.startsWith('https:')
}

/** Attributes of a link: external ones open a new tab that cannot reach back. */
export function linkProps(href: string): { href: string; target?: string; rel?: string } {
  return opensNewTab(href) ? { href, target: '_blank', rel: 'noopener noreferrer' } : { href }
}

export type Segment = { text: string; href?: string }

// Candidates: a scheme we allow, then anything up to whitespace or a
// character that cannot end a URL in running text.
const CANDIDATE = /\b(?:https?:\/\/|mailto:|tel:|geo:)[^\s<>"'`]+/gi
const TRAILING = /[.,;:!?'"]+$/

/** Splits text into plain parts and links. Nothing here is ever HTML. */
export function linkify(text: string): Segment[] {
  const out: Segment[] = []
  let last = 0
  for (const match of text.matchAll(CANDIDATE)) {
    let url = match[0].replace(TRAILING, '')
    // A closing bracket ends the URL unless the URL opened one.
    for (const [open, close] of [['(', ')'], ['[', ']']] as const) {
      while (url.endsWith(close) && count(url, close) > count(url, open)) url = url.slice(0, -1)
    }
    const href = safeUrl(url)
    const start = match.index
    if (!href || url === '') continue
    if (start > last) out.push({ text: text.slice(last, start) })
    out.push({ text: url, href })
    last = start + url.length
  }
  if (last < text.length) out.push({ text: text.slice(last) })
  return out
}

function count(s: string, c: string): number {
  let n = 0
  for (const ch of s) if (ch === c) n++
  return n
}
