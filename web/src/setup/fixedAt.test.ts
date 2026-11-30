// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from 'vitest'
import { fixedAt } from './fixedAt.ts'

describe('where a setting fixed at start was given', () => {
  it('names the environment variable when it came from the environment', () => {
    expect(fixedAt({ value: 'https://notify.example.com', locked: true, by: 'SKIRL_BASE_URL' })).toBe(
      "Set with SKIRL_BASE_URL in Skirl's environment (a .env file, or the container's or service's settings); change it there and restart Skirl.",
    )
  })

  it('names the flag when it came from a flag', () => {
    expect(fixedAt({ value: '', locked: true, by: '--base-url' })).toBe('Set on the command line (--base-url); change it there and restart Skirl.')
  })

  it('names both for settings given both ways, and only the locked ones', () => {
    const text = fixedAt({ value: true, locked: true, by: '--behind-proxy' }, { value: [], locked: true, by: 'SKIRL_TRUSTED_PROXIES' }, { value: '', locked: false })
    expect(text).toBe(
      "Set with SKIRL_TRUSTED_PROXIES in Skirl's environment (a .env file, or the container's or service's settings) and on the command line (--behind-proxy); change it there and restart Skirl.",
    )
  })

  it('says both ways when the server does not say which', () => {
    expect(fixedAt({ value: '', locked: true })).toContain('a command-line flag or an environment variable')
  })
})
