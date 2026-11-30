// SPDX-License-Identifier: AGPL-3.0-only

// docs/specs/T3.md, "Add to the T2 coverage work": every sender's steps,
// followed exactly with the default settings, produce at least one delivered
// message. This fails when a sender in SENDERS has no runner: no row in
// e2e/senderRuns.ts, or no entry in the RUNNERS of the spec that row names.
// The spec itself checks, per sender, that the runner rendered the steps
// with the defaults and that a message arrived.

import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { describe, expect, it } from 'vitest'
import { runsIn, SENDER_RUNS, type SenderRun } from '../e2e/senderRuns.ts'
import { SENDERS } from '../src/topic/senders.ts'

const E2E = new URL('../e2e', import.meta.url).pathname

/** The keys of a spec's `const RUNNERS … = { … }` object, as written. */
function runnerKeys(spec: SenderRun['spec']): string[] {
  const text = readFileSync(join(E2E, spec), 'utf8')
  const start = text.search(/^const RUNNERS\b.*= \{$/m)
  expect(start, `${spec} has no const RUNNERS = {`).toBeGreaterThan(-1)
  const block = text.slice(start, text.indexOf('\n}\n', start))
  return [...block.matchAll(/^ {2}'?([a-z][a-z-]*)'?: /gm)].map((m) => m[1]).sort()
}

describe('every sender delivers with its steps as shown', () => {
  it('has a row in e2e/senderRuns.ts for each sender, and none for a sender that is gone', () => {
    expect(Object.keys(SENDER_RUNS).sort()).toEqual(SENDERS.map((s) => s.id).sort())
  })

  for (const spec of ['integrations.spec.ts', 'webhooks.spec.ts'] as const) {
    it(`${spec}: has a runner for each sender it is named for, and checks them against the table`, () => {
      expect(runnerKeys(spec)).toEqual(runsIn(spec))
      expect(readFileSync(join(E2E, spec), 'utf8')).toContain(`runsIn('${spec}')`)
    })
  }

  it('says why for a sender that is not run for real, and what covers it instead', () => {
    for (const [id, r] of Object.entries(SENDER_RUNS)) {
      expect(r.note.length, id).toBeGreaterThan(20)
      if (r.how !== 'real') expect(r.note, `${id}: say why it is a ${r.how}`).toMatch(/cannot|too heavy|needs|as any tool|companion|rebuilt/)
    }
  })
})
