// SPDX-License-Identifier: AGPL-3.0-only

// Help writes every time as people write it: "1 minute", "10 minutes",
// "500 ms", "2 hours", "1 day" (RC1, the owner's review of PR 31, item 4).
// Its prose never has a time as Go writes it ("1m0s", "500ms", "5s"); code
// may, where a program reads it (`since=10m`, `In: 30m`, `--expires 12h`),
// but never Go's own way of writing a whole minute or hour ("1m0s",
// "1h0m0s"), which no person types. Template functions are the one
// exception: ntfy's ago, duration, durationRound and dateModify read and
// write Go's forms (test/compat holds Skirl's to ntfy's answers), and
// template-functions.md, made from internal/tmpl/funcs/docs*.go, says so.
const GO_FORMS_DOCUMENTED = 'template-functions.md'

import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { describe, expect, it } from 'vitest'
import { GO_STYLE_TIME } from '../src/lib/duration.ts'

const HELP = new URL('../../docs/help', import.meta.url).pathname
const PAGES = readdirSync(HELP).filter((f) => f.endsWith('.md'))

/** Go's String() of a whole minute or of an hour and more: "1m0s", "10m0s", "1h0m0s", "2h30m0s". */
const GO_WHOLE = /\b\d+h\d+m\d+(?:\.\d+)?s\b|\b\d+m0s\b/

/** A page in two: the prose, and its code (fenced blocks and `inline` spans). */
function split(md: string): { prose: string[]; code: string[] } {
  const prose: string[] = []
  const code: string[] = []
  let fence = false
  for (const line of md.split('\n')) {
    if (/^\s*(```|~~~)/.test(line)) {
      fence = !fence
      continue
    }
    if (fence || /^<!--/.test(line)) {
      code.push(line)
      continue
    }
    code.push(...[...line.matchAll(/`([^`]+)`/g)].map((m) => m[1]))
    // A link's address is not prose either.
    prose.push(line.replace(/`[^`]+`/g, ' ').replace(/\]\([^)]*\)/g, '] '))
  }
  return { prose, code }
}

describe('Help writes times as people write them', () => {
  it('has pages to read', () => {
    expect(PAGES.length).toBeGreaterThan(30)
  })

  it.each(PAGES.filter((p) => p !== GO_FORMS_DOCUMENTED))('%s: no time as Go writes it in the prose', (page) => {
    const { prose } = split(readFileSync(join(HELP, page), 'utf8'))
    expect(prose.filter((l) => GO_STYLE_TIME.test(l))).toEqual([])
  })

  it.each(PAGES.filter((p) => p !== GO_FORMS_DOCUMENTED))('%s: no "1m0s" even in code', (page) => {
    const { code } = split(readFileSync(join(HELP, page), 'utf8'))
    expect(code.filter((l) => GO_WHOLE.test(l))).toEqual([])
  })

  it('finds what it looks for', () => {
    expect(split('One back every **1m0s** unless changed.').prose.some((l) => GO_STYLE_TIME.test(l))).toBe(true)
    expect(split('A time such as 5s or `5s`.').prose.some((l) => GO_STYLE_TIME.test(l))).toBe(true)
    expect(split('Written `5s` or `since=10m`.').prose.some((l) => GO_STYLE_TIME.test(l))).toBe(false)
    expect(split('```\nevery=10m0s\n```').code.some((l) => GO_WHOLE.test(l))).toBe(true)
    expect(['1m0s', '10m0s', '1h0m0s', '2h30m0s', '2h5m10s'].every((t) => GO_WHOLE.test(t))).toBe(true)
    expect(['10m', '1h30m', '30s', '5s', '12h'].some((t) => GO_WHOLE.test(t))).toBe(false)
  })
})
