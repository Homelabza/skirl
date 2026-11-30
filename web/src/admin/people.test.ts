// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from 'vitest'
import type { Person } from '../api/types.ts'
import { deleteSummary, generatePassword } from './people.ts'

describe('generatePassword', () => {
  it('makes 20 characters without look-alikes, different each time', () => {
    const seen = new Set<string>()
    for (let i = 0; i < 50; i++) {
      const pw = generatePassword()
      expect(pw).toMatch(/^[a-km-np-zA-HJ-NP-Z2-9]{20}$/)
      seen.add(pw)
    }
    expect(seen.size).toBe(50)
  })
})

describe('deleteSummary', () => {
  const ben: Person = {
    id: 7, username: 'ben', display_name: '', role: 'member', can_create_topics: true, created_at: 1, disabled: false,
    last_login_at: 0, devices: { receiving: 1, failing: 1 }, tokens: 1,
  }

  // docs/specs/T3.md, item 13: the confirmation says what goes and what stays.
  it('names what goes, counted, and that messages and their files stay', () => {
    const s = deleteSummary(ben)
    expect(s.goes).toContain('the account and its sign-ins')
    expect(s.goes).toContain('1 token')
    expect(s.goes).toContain('2 devices')
    expect(s.goes).toContain('access to topics')
    expect(s.stays).toContain('messages')
    expect(s.stays).toContain('their files')
    expect(s.stays).toContain('topics they made')
  })
})
