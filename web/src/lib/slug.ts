// SPDX-License-Identifier: AGPL-3.0-only

/**
 * GitHub's anchor for a heading's text, as scripts/linkcheck makes it: lower
 * case, links as their text, letters, digits, - and _ kept, spaces as -,
 * everything else dropped. The help pages read the same on GitHub and in
 * the app, so a link to a heading works in both.
 */
export function slug(heading: string): string {
  const text = heading.replace(/\[([^\]]*)\]\([^)]*\)/g, '$1').toLowerCase()
  let out = ''
  for (const ch of text) {
    if (ch === ' ') out += '-'
    else if (ch === '-' || ch === '_' || /[\p{L}\p{N}]/u.test(ch)) out += ch
  }
  return out
}

/** The anchors of a Markdown page's headings, repeats numbered -1, -2, … as GitHub does. */
export function anchorsOf(markdown: string): Set<string> {
  const out = new Set<string>()
  const count = new Map<string, number>()
  let fenced = false
  for (const line of markdown.split('\n')) {
    const t = line.trim()
    if (t.startsWith('```') || t.startsWith('~~~')) {
      fenced = !fenced
      continue
    }
    if (fenced) continue
    const m = /^(#{1,6})\s+(.*?)\s*#*\s*$/.exec(line)
    if (!m) continue
    const s = slug(m[2].replace(/`/g, ''))
    const n = count.get(s) ?? 0
    count.set(s, n + 1)
    out.add(n > 0 ? `${s}-${n}` : s)
  }
  return out
}
