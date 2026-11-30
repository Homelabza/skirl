// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from 'vitest'
import { coversPrivateNetworks, defaultChoice, narrowed, networkOf } from './trustList.ts'

const OLD = ['127.0.0.0/8', '::1', '10.0.0.0/8', '172.16.0.0/12', '192.168.0.0/16', 'fc00::/7']
const NEW = ['127.0.0.0/8', '::1']

describe('the list "Trust this proxy" saves (AUTH2)', () => {
  it('trusts the proxy it saw, never every private network', () => {
    expect(narrowed(NEW, '172.18.0.2')).toEqual(['127.0.0.0/8', '::1', '172.18.0.2'])
    expect(narrowed(NEW, '172.18.0.0/16')).toEqual(['127.0.0.0/8', '::1', '172.18.0.0/16'])
    // The old default, kept on upgrade, is narrowed to the proxy.
    expect(narrowed(OLD, '172.18.0.2')).toEqual(['127.0.0.0/8', '::1', '172.18.0.2'])
    // A proxy on this machine is trusted already.
    expect(narrowed(OLD, '127.0.0.1')).toEqual(NEW)
    // Entries of the admin's own stay; one that covers the proxy is enough.
    expect(narrowed([...NEW, '203.0.113.10'], '192.168.1.2')).toEqual([...NEW, '203.0.113.10', '192.168.1.2'])
    expect(narrowed([...NEW, '172.18.0.0/16'], '172.18.0.2')).toEqual([...NEW, '172.18.0.0/16'])
    expect(coversPrivateNetworks(narrowed(OLD, '10.0.0.5'))).toBe(false)
  })
  it('a proxy that cannot be read adds nothing', () => {
    expect(narrowed(OLD, '')).toEqual(NEW)
  })
  it('knows the networks a proxy may move within', () => {
    expect(networkOf('172.18.0.2')).toBe('172.18.0.0/16')
    expect(networkOf('192.168.1.2')).toBe('192.168.1.0/24')
    expect(networkOf('10.0.4.7')).toBe('10.0.4.0/24')
    expect(networkOf('fd12:3456:789a:1::5')).toBe('fd12:3456:789a:1::/64')
    expect(networkOf('127.0.0.1')).toBeNull()
    expect(networkOf('::1')).toBeNull()
    expect(networkOf('203.0.113.10')).toBeNull()
    expect(defaultChoice('172.18.0.2')).toBe('network')
    expect(defaultChoice('192.168.1.2')).toBe('address')
    expect(defaultChoice('203.0.113.10')).toBe('address')
  })
  it('says when a list covers every private network', () => {
    expect(coversPrivateNetworks(OLD)).toBe(true)
    expect(coversPrivateNetworks(['0.0.0.0/0'])).toBe(true)
    expect(coversPrivateNetworks(NEW)).toBe(false)
    expect(coversPrivateNetworks(['10.0.0.0/8', '172.16.0.0/12'])).toBe(false)
  })
})
