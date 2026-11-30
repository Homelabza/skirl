// SPDX-License-Identifier: AGPL-3.0-only

// The function reference, docs/help/template-functions.md (made from the
// code by scripts/helpfuncs), read for the template editor's search.

export type Fn = { name: string; group: string; what: string; example: string }

/** The functions of the reference page, in its order. */
export function parseReference(md: string): Fn[] {
  const out: Fn[] = []
  let group = ''
  let current: Fn | null = null
  for (const line of md.split('\n')) {
    if (line.startsWith('## ')) group = line.slice(3).trim()
    else if (line.startsWith('### ')) {
      current = { name: line.slice(4).trim(), group, what: '', example: '' }
      out.push(current)
    } else if (current && line.trim() !== '') {
      if (!current.what) current.what = line.trim()
      else if (!current.example) current.example = line.trim().replace(/ → .*$/, '').replace(/^`+ ?| ?`+$/g, '')
    }
  }
  return out
}

/** The functions matching a search: by name first, then by what they do. */
export function findFunctions(all: Fn[], query: string, max = 8): Fn[] {
  const q = query.trim().toLowerCase()
  if (!q) return []
  const byName = all.filter((f) => f.name.toLowerCase().includes(q))
  const byWhat = all.filter((f) => !byName.includes(f) && f.what.toLowerCase().includes(q))
  return [...byName.sort((a, b) => Number(!a.name.toLowerCase().startsWith(q)) - Number(!b.name.toLowerCase().startsWith(q))), ...byWhat].slice(0, max)
}
