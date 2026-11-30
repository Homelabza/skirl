// SPDX-License-Identifier: AGPL-3.0-only

// docs/specs/T3.md, section H: a Help sentence that only a real device can
// confirm is marked <!-- device: docs/testing/devices.md#<section> -->, and
// the section it names (a device, or one of its parts) is the checklist for
// it. The mark is hidden in the app and on GitHub. docs/testing/devices.md
// (docs/specs/T5.md, section 4) holds every device's checks.

import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { describe, expect, it } from 'vitest'

const ROOT = new URL('../..', import.meta.url).pathname
const HELP = join(ROOT, 'docs/help')
const slug = (heading: string) => heading.toLowerCase().replace(/[^a-z0-9 -]/g, '').trim().replace(/ /g, '-')

describe('device marks in Help', () => {
  const marks = readdirSync(HELP)
    .filter((f) => f.endsWith('.md'))
    .flatMap((f) => [...readFileSync(join(HELP, f), 'utf8').matchAll(/<!-- device: (\S+?)#(\S+) -->/g)].map((m) => ({ page: f, file: m[1], section: m[2] })))

  it('marks the sentences the device checklist covers', () => {
    expect(marks.length).toBeGreaterThanOrEqual(5)
  })

  it('names the one device checklist', () => {
    for (const m of marks) expect(m.file, `${m.page}: ${m.file}#${m.section}`).toBe('docs/testing/devices.md')
  })

  it('names a checklist section that exists', () => {
    for (const m of marks) {
      const text = readFileSync(join(ROOT, m.file), 'utf8')
      const sections = [...text.matchAll(/^###? (.+)$/gm)].map((h) => slug(h[1]))
      expect(sections, `${m.page}: ${m.file}#${m.section}`).toContain(m.section)
    }
  })
})
