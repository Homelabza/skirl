// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from 'vitest'
import { safeNext } from './client.ts'

const origin = 'https://skirl.example.com'

describe('safeNext', () => {
  it('keeps paths inside the app', () => {
    expect(safeNext('/topics/alerts?filter=unread', origin)).toBe('/topics/alerts?filter=unread')
    expect(safeNext('/m/wze9zgqK41Ab', origin)).toBe('/m/wze9zgqK41Ab')
    expect(safeNext('/search?q=a%20b#x', origin)).toBe('/search?q=a%20b#x')
  })

  it('returns an admin to the wizard after signing in', () => {
    expect(safeNext('/setup?step=2', origin)).toBe('/setup?step=2')
  })

  it('sends everything else to the inbox', () => {
    for (const bad of [
      null,
      '',
      'inbox',
      'https://evil.example/',
      '//evil.example/',
      '/\\\\evil.example/',
      '/\\tevil.example',
      '/\t/evil.example/',
      '/\n/evil.example/',
      'javascript:alert(1)',
      '/login',
      '/login?next=/inbox',
    ]) {
      expect(safeNext(bad, origin), String(bad)).toBe('/inbox')
    }
  })
})
