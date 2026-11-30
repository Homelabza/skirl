// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from 'vitest'
import * as worker from '../sw/actions.ts'
import { ALLOWED_CACHE, ALLOWED_URL, allowancesIn } from './allowedActions.ts'

// The page and the worker read one document (the app may not import the
// worker's code, so the format is written twice).
describe('allowances, as the page reads them', () => {
  it('are kept where the worker keeps them, in the same form', () => {
    expect(ALLOWED_CACHE).toBe(worker.ALLOWED_CACHE)
    expect(ALLOWED_URL).toBe(worker.ALLOWED_URL)
    const doc = { v: 1, allowed: worker.withAllowance([], { user: 3, topic: 'nas', origin: 'http://10.0.0.5:8080', at: 9 }) }
    expect(allowancesIn(JSON.parse(JSON.stringify(doc)))).toEqual(worker.readAllowances(doc))
    for (const bad of [null, 'x', { allowed: [{ user: '3', topic: 'nas', origin: 'x', at: 1 }, 4] }]) expect(allowancesIn(bad)).toEqual(worker.readAllowances(bad))
  })
})
