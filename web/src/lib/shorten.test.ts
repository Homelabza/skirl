// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from 'vitest'
import { shorten } from './shorten.ts'

describe('shorten', () => {
  it('keeps short text, and cuts long text at a character with …', () => {
    expect(shorten('hello', 5)).toBe('hello')
    expect(shorten('hello world', 7)).toBe('hello…')
    expect(shorten('abc', 1)).toBe('…')
    expect(shorten('abc', 0)).toBe('')
  })

  it('never cuts an emoji in half', () => {
    // Each 🙂 is two UTF-16 units: slice(0, 3) would leave half of the second.
    expect(shorten('🙂🙂🙂🙂', 3)).toBe('🙂🙂…')
    expect(shorten('🙂🙂', 2)).toBe('🙂🙂')
    expect(shorten('a'.repeat(79) + '🙂🙂', 80)).toBe(`${'a'.repeat(79)}…`)
  })
})
