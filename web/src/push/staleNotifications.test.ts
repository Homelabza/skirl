// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from 'vitest'
import { shownOf, staleNotes } from './staleNotifications.ts'

describe('shownOf', () => {
  it('reads what the worker stored, or what a declarative push carried', () => {
    expect(shownOf({ id: 'aaaaaaaaaaaa', time: 1, url: '/m/aaaaaaaaaaaa' })).toEqual({ id: 'aaaaaaaaaaaa', placeholder: false })
    expect(shownOf({ skirl: { v: 1, id: 'bbbbbbbbbbbb' } })).toEqual({ id: 'bbbbbbbbbbbb', placeholder: false })
    expect(shownOf({ id: 'cccccccccccc', withdrawn: true })).toEqual({ id: 'cccccccccccc', placeholder: true })
    expect(shownOf(null)).toEqual({ id: '', placeholder: false })
  })
})

describe('staleNotes', () => {
  it("closes the placeholders and the notifications of messages that are no longer there, never a test's", () => {
    const shown = [
      { id: 'aaaaaaaaaaaa', placeholder: false },
      { id: 'bbbbbbbbbbbb', placeholder: false },
      { id: '', placeholder: false },
      { id: 'cccccccccccc', placeholder: true },
    ]
    expect(staleNotes(shown, new Set(['aaaaaaaaaaaa', 'cccccccccccc']))).toEqual([1, 3])
  })
})
