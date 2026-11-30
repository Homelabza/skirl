// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from 'vitest'
import { noLongerTrusted, parsePrefix, signOutText } from './signOut.ts'

// docs/specs/T3.md, item 3: which proxy saves sign people out, and what the
// question before one says.

const on = (...trusted: string[]) => ({ enabled: true, trusted })
const off = (...trusted: string[]) => ({ enabled: false, trusted })

describe('noLongerTrusted', () => {
  it('is everything when proxy mode goes off', () => {
    expect(noLongerTrusted(on('172.16.0.0/12', '127.0.0.1'), off('172.16.0.0/12', '127.0.0.1'))).toEqual(['172.16.0.0/12', '127.0.0.1'])
  })

  it('is nothing when proxy mode was off, or goes on', () => {
    expect(noLongerTrusted(off('172.16.0.0/12'), off())).toEqual([])
    expect(noLongerTrusted(off('172.16.0.0/12'), on('10.0.0.0/8'))).toEqual([])
  })

  it('is nothing when the new list still holds every address', () => {
    expect(noLongerTrusted(on('172.18.0.5'), on('172.16.0.0/12'))).toEqual([])
    expect(noLongerTrusted(on('172.18.0.0/16', '::1'), on('::1/128', '172.0.0.0/8', '10.0.0.0/8'))).toEqual([])
    expect(noLongerTrusted(on('fc00::/7'), on('fc00::/7'))).toEqual([])
    expect(noLongerTrusted(on('::ffff:10.1.2.3'), on('::ffff:10.0.0.0/104'))).toEqual([])
  })

  it('names what goes', () => {
    expect(noLongerTrusted(on('172.16.0.0/12', '10.0.0.0/8'), on('172.18.0.0/16', '10.0.0.0/8'))).toEqual(['172.16.0.0/12'])
    expect(noLongerTrusted(on('fc00::/7'), on('fd00::/8'))).toEqual(['fc00::/7'])
    expect(noLongerTrusted(on('172.18.0.5'), on())).toEqual(['172.18.0.5'])
    // An address of the other family covers nothing.
    expect(noLongerTrusted(on('127.0.0.1'), on('::1'))).toEqual(['127.0.0.1'])
  })

  it('asks when it cannot read the lists', () => {
    expect(noLongerTrusted(on('172.18.0.5'), on('not an address'))).toEqual(['172.18.0.5'])
    expect(parsePrefix('10.0.0.0/33')).toBeNull()
    expect(parsePrefix('1:2:3:4:5:6:7:8:9')).toBeNull()
    expect(parsePrefix('256.0.0.1')).toBeNull()
  })
})

describe('signOutText', () => {
  it('says how many are signed in and that they sign in again', () => {
    expect(signOutText(on('172.16.0.0/12'), off('172.16.0.0/12'), { people: 3, sessions: 5 })).toBe(
      '3 people are signed in now. Turning proxy mode off signs out everyone who uses Skirl over HTTPS through the proxy: they will have to sign in again, on every browser and phone. This browser stays signed in.',
    )
    expect(signOutText(on('172.16.0.0/12'), on('10.0.0.0/8'), { people: 1, sessions: 1 })).toMatch(
      /^1 person is signed in now\. No longer trusting 172\.16\.0\.0\/12 signs out everyone who uses Skirl over HTTPS through it: they will have to sign in again/,
    )
    expect(signOutText(on('172.16.0.0/12'), off(), null)).toMatch(/^Skirl could not count who is signed in\. Turning proxy mode off/)
  })
})
