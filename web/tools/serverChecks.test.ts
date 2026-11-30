// SPDX-License-Identifier: AGPL-3.0-only

import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { describe, expect, it } from 'vitest'
import type { ServerCheck } from '../src/api/types.ts'
import { cardsOf } from '../src/setup/diagnosticsCards.ts'
import { SERVER_CHECKS } from '../src/setup/serverChecks.ts'

// docs/specs/T3.md, item 4: every server check has a place on Diagnostics.
// The checks are found in the server's code, as cmd/skirl/helpmap_test.go
// finds them, so a check added there fails here until it has a card.

const DIAGNOSTICS = new URL('../../internal/diagnostics', import.meta.url).pathname

function checkIDs(): string[] {
  const src = readdirSync(DIAGNOSTICS)
    .filter((f) => f.endsWith('.go') && !f.endsWith('_test.go'))
    .map((f) => readFileSync(join(DIAGNOSTICS, f), 'utf8'))
    .join('\n')
  return [...new Set([...src.matchAll(/Check\{ID:\s*"([a-z-]+)"/g)].map((m) => m[1]))].sort()
}

const here = { https: true, hostname: 'notify.example.com' }

describe('every server check has a place on Diagnostics', () => {
  const ids = checkIDs()

  it('finds the checks in the code', () => {
    expect(ids.length).toBeGreaterThanOrEqual(5)
    expect(ids).toEqual(expect.arrayContaining(['database', 'devices', 'deliveries']))
  })

  it('names a card for each', () => {
    expect(ids.filter((id) => !(id in SERVER_CHECKS))).toEqual([])
    expect(Object.keys(SERVER_CHECKS).filter((id) => !ids.includes(id))).toEqual([])
  })

  it('shows each one on its card, which then has What to do', () => {
    for (const id of ids) {
      const c: ServerCheck = { id: id as ServerCheck['id'], status: 'warn', found: `Found for ${id}.`, fix: `Fix ${id}.` }
      const holding = cardsOf(null, [c], false, here).filter((card) => card.server.some((s) => s.id === id))
      expect(holding.map((card) => card.id), id).toHaveLength(1)
      expect(holding[0].status, id).toBe('warn')
    }
  })
})
