// SPDX-License-Identifier: AGPL-3.0-only

// docs/specs/RC4.md, section 7: where to allow notifications again once
// they are blocked is said in one place, web/src/push/state.ts (UNBLOCK),
// for each place Skirl runs. The card and Check this device show its rows;
// Help → Phones shows the whole table, made here from it; and the device
// checklist's Desktop Safari section quotes the two rows a Mac shows, the
// Safari tab's and the Dock app's. After changing a row:
// cd web && npm run help-unblock

import { readFileSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'
import { describe, expect, it } from 'vitest'
import { UNBLOCK } from '../src/push/state.ts'

const ROOT = new URL('../..', import.meta.url).pathname
const PHONES = join(ROOT, 'docs/help/phones.md')
const DEVICES = join(ROOT, 'docs/testing/devices.md')
const update = !!process.env.UPDATE_HELP
const hint = 'run: cd web && npm run help-unblock'

const BEGIN = '<!-- generated:unblock -->\n'
const END = '<!-- end:unblock -->'

/** Help's table: each place Skirl runs, and what to do there. */
export function unblockMarkdown(): string {
  const rows = Object.values(UNBLOCK).map((r) => `| ${r.where} | ${r.steps} |`)
  return ['| Where Skirl runs | What to do |', '|---|---|', ...rows, ''].join('\n')
}

/** A section of a Markdown file, from its ## heading to the next. */
function section(doc: string, heading: string): string {
  return doc.split(`\n## ${heading}\n`)[1]?.split('\n## ')[0] ?? ''
}

describe('allowing blocked notifications again', () => {
  it('Help → Phones shows the table the app uses', () => {
    let doc = readFileSync(PHONES, 'utf8')
    const i = doc.indexOf(BEGIN)
    const j = doc.indexOf(END)
    expect(i >= 0 && j > i, `docs/help/phones.md has no ${BEGIN.trim()} … ${END} block`).toBe(true)
    if (update) writeFileSync(PHONES, (doc = doc.slice(0, i + BEGIN.length) + unblockMarkdown() + doc.slice(j)))
    expect(doc.slice(i + BEGIN.length, doc.indexOf(END)), `docs/help/phones.md's table differs from web/src/push/state.ts: ${hint}`).toBe(unblockMarkdown())
  })

  it('the device checklist expects the words a Mac shows, in a Safari tab and in the Dock app', () => {
    const safari = section(readFileSync(DEVICES, 'utf8'), 'Desktop Safari')
    expect(safari, 'docs/testing/devices.md has a Desktop Safari section').not.toBe('')
    for (const w of ['safari-tab', 'dock-app'] as const) {
      expect(safari, `docs/testing/devices.md, Desktop Safari: quote UNBLOCK['${w}'] as the app says it`).toContain(`"${UNBLOCK[w].steps}"`)
    }
  })

  it('makes the table Help shows', () => {
    const md = unblockMarkdown()
    expect(md.split('\n')).toHaveLength(Object.keys(UNBLOCK).length + 3)
    expect(md).toContain("| Skirl in a Mac's Dock (Safari's File → Add to Dock) | This app has its own setting, apart from Safari's:")
    // A cell with a | would split the row.
    for (const r of Object.values(UNBLOCK)) expect(`${r.where}${r.steps}`).not.toContain('|')
  })
})
