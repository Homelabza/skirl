// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from 'vitest'
import { emojiText } from './emojiText.ts'

describe('a tag emoji on the screen', () => {
  it('shows the marks the emoji fonts draw black in their text form', () => {
    expect(emojiText('\u2714\uFE0F')).toBe('\u2714\uFE0E')
    expect(emojiText('\u2716\uFE0F Build failed')).toBe('\u2716\uFE0E Build failed')
    expect(emojiText('\u2122\uFE0F \u3030\uFE0F')).toBe('\u2122\uFE0E \u3030\uFE0E')
    // Without a variation selector, as in running text.
    expect(emojiText('Skirl\u2122')).toBe('Skirl\u2122\uFE0E')
  })

  it('leaves every other emoji, and one already in its text form, as it is', () => {
    for (const e of ['✅', '❌', '⚠\uFE0F', '🚨', '💾', '\u2714\uFE0E', '◼\uFE0F', '➕']) expect(emojiText(e)).toBe(e)
    expect(emojiText(emojiText('\u2714\uFE0F'))).toBe('\u2714\uFE0E')
  })
})
