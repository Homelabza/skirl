// SPDX-License-Identifier: AGPL-3.0-only

// For unit tests: React's static markup read back as a tree, so a test
// can find a page's parts by class, attribute or role and read their text
// as a reader would (the unit tests run in Node, with no DOM). Only what
// renderToStaticMarkup writes: well-formed, void elements closed with "/>".

export type El = { tag: string; attrs: Record<string, string>; children: (El | string)[] }

const VOID = new Set(['area', 'base', 'br', 'col', 'embed', 'hr', 'img', 'input', 'link', 'meta', 'source', 'track', 'wbr'])
const ENTITIES: Record<string, string> = { amp: '&', lt: '<', gt: '>', quot: '"', '#x27': "'", '#39': "'", nbsp: ' ' }

const decode = (s: string) => s.replace(/&(amp|lt|gt|quot|#x27|#39|nbsp);/g, (_, e: string) => ENTITIES[e])

export function parse(html: string): El {
  const root: El = { tag: '#root', attrs: {}, children: [] }
  const stack = [root]
  const token = /<!--[\s\S]*?-->|<\/([\w-]+)\s*>|<([\w-]+)((?:\s+[^\s=/>]+(?:="[^"]*")?)*)\s*(\/?)>|([^<]+)/g
  for (const m of html.matchAll(token)) {
    const top = stack[stack.length - 1]
    if (m[1]) {
      stack.pop()
    } else if (m[2]) {
      const attrs: Record<string, string> = {}
      for (const a of (m[3] ?? '').matchAll(/([^\s=]+)(?:="([^"]*)")?/g)) attrs[a[1]] = decode(a[2] ?? '')
      const el: El = { tag: m[2], attrs, children: [] }
      top.children.push(el)
      if (!m[4] && !VOID.has(m[2])) stack.push(el)
    } else if (m[5]) {
      top.children.push(decode(m[5]))
    }
  }
  return root
}

/** Every element under el (el itself included) that matches. */
export function all(el: El, match: (e: El) => boolean): El[] {
  const out: El[] = match(el) ? [el] : []
  for (const c of el.children) if (typeof c !== 'string') out.push(...all(c, match))
  return out
}

export function first(el: El, match: (e: El) => boolean): El | undefined {
  return all(el, match)[0]
}

export const hasClass = (name: string) => (e: El) => (e.attrs.class ?? '').split(/\s+/).includes(name)

/**
 * The text a reader sees, spaces made single: without what only a screen
 * reader hears (visually-hidden) and without "Learn more" links.
 */
export function text(el: El | undefined): string {
  if (!el) return ''
  const walk = (e: El): string => {
    if (hasClass('visually-hidden')(e) || hasClass('learn-more')(e)) return ''
    return e.children.map((c) => (typeof c === 'string' ? c : walk(c))).join('')
  }
  return walk(el).replace(/\s+/g, ' ').trim()
}
