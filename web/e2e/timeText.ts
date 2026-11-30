// SPDX-License-Identifier: AGPL-3.0-only

// RC1, the owner's review of PR 31, item 4: every time a page shows reads as
// people write it ("1 minute", "500 ms"), never as Go writes it ("1m0s",
// "500ms"). Run in the page (page.evaluate) with lib/duration.ts's
// GO_STYLE_TIME.source: the text a reader sees and the fields' values, but
// not code (pre, code, kbd, samp), where a header or a template may be
// written as a program reads it.

/** Each time on the page written as Go writes it, with a little of the text around it. */
export function goStyleTimes(source: string): string[] {
  const re = new RegExp(source, 'g')
  const found: string[] = []
  const look = (text: string, where: string) => {
    for (const m of text.matchAll(re)) found.push(`${where}: “…${text.slice(Math.max(0, m.index - 30), m.index + m[0].length + 30).trim()}…”`)
  }
  const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT)
  for (let n = walker.nextNode(); n; n = walker.nextNode()) {
    const el = n.parentElement
    if (!el || el.closest('pre, code, kbd, samp, script, style, textarea')) continue
    look(n.textContent ?? '', el.tagName.toLowerCase())
  }
  for (const input of document.querySelectorAll<HTMLInputElement>('input')) {
    if (['text', 'search', 'number', ''].includes(input.type)) look(input.value, `the field ${input.labels?.[0]?.textContent ?? input.name}`)
  }
  return found
}
