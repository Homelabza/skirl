// SPDX-License-Identifier: AGPL-3.0-only

/**
 * s in at most n characters: a longer one keeps its first n-1 and ends
 * with "…", never cutting an emoji or an accented letter in half (as
 * internal/shorten on the server, docs/specs/T3.md, D12).
 */
export function shorten(s: string, n: number): string {
  if (n <= 0) return ''
  if (s.length <= n) return s // never more characters than UTF-16 units
  const chars = Array.from(s)
  if (chars.length <= n) return s
  return `${chars.slice(0, n - 1).join('').trimEnd()}…`
}
