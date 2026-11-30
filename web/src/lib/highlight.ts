// SPDX-License-Identifier: AGPL-3.0-only

// Emphasis for search results. The server matches words the way SQLite's
// unicode61 tokenizer splits them: runs of letters and digits, case and
// diacritics ignored. A word with punctuation inside ("pve-01",
// "floppy_disk") is a phrase of adjacent tokens, and the last word may be a
// prefix. This marks the same matches in the text, as ranges; the caller
// renders them with <mark>, never as HTML.

export type Piece = { text: string; mark: boolean }

const TOKEN = /[\p{L}\p{N}\p{Co}]/u

function fold(s: string): string {
  return s.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase()
}

/** Splits a search query the way the server does. */
export function searchWords(q: string): string[] {
  return q.split(/\s+/).filter((w) => w !== '')
}

/** The server's limits on a search (internal/api/native_inbox.go). */
export const MAX_SEARCH_WORDS = 8
export const MAX_SEARCH_BYTES = 200

/**
 * What is wrong with a search the server would refuse (400, code 40098),
 * said before it is sent; null when it can be sent.
 */
export function searchProblem(q: string): string | null {
  if (searchWords(q).length > MAX_SEARCH_WORDS) return `Search for up to ${MAX_SEARCH_WORDS} words.`
  if (new TextEncoder().encode(q).length > MAX_SEARCH_BYTES) return `Search for up to ${MAX_SEARCH_BYTES} bytes of text.`
  return null
}

type Token = { start: number; end: number; folded: string }

/** Tokens of a list of characters, with their positions. */
function tokenize(chars: string[]): Token[] {
  const out: Token[] = []
  let cur: Token | null = null
  chars.forEach((ch, i) => {
    if (TOKEN.test(ch)) {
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

/** How many characters of a token cover the first n folded characters. */
function prefixEnd(chars: string[], t: Token, n: number): number {
  let len = 0
  for (let i = t.start; i < t.end; i++) {
    len += fold(chars[i]).length
    if (len >= n) return i + 1
  }
  return t.end
}

export function highlight(text: string, words: string[]): Piece[] {
  if (!text) return []
  const chars = Array.from(text)
  const toks = tokenize(chars)
  const marked = new Array<boolean>(chars.length).fill(false)
  words.forEach((word, wi) => {
    const want = tokenize(Array.from(word)).map((t) => t.folded)
    if (want.length === 0) return
    const prefix = wi === words.length - 1
    for (let i = 0; i + want.length <= toks.length; i++) {
      const lastIdx = want.length - 1
      let ok = true
      for (let j = 0; j < want.length && ok; j++) {
        const have = toks[i + j].folded
        ok = j === lastIdx && prefix ? have.startsWith(want[j]) : have === want[j]
      }
      if (!ok) continue
      const last = toks[i + lastIdx]
      const end = prefix ? prefixEnd(chars, last, want[lastIdx].length) : last.end
      for (let k = toks[i].start; k < end; k++) marked[k] = true
    }
  })
  const out: Piece[] = []
  chars.forEach((ch, i) => {
    const prev = out[out.length - 1]
    if (prev && prev.mark === marked[i]) prev.text += ch
    else out.push({ text: ch, mark: marked[i] })
  })
  return out
}
