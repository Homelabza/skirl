// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from 'vitest'
import type { Probe } from './checks.ts'
import { guessProxy, looksDirect } from './proxy.ts'

const fwd = { for: '', proto: '', host: '', port: '', server: '', real_ip: '', via: '', cf: false }
const probe = (f: Partial<Probe['forwarded']> = {}): Probe => ({
  remote: '172.18.0.5',
  remote_kind: 'private',
  scheme_seen: 'http',
  host_seen: 'x',
  visitor: '172.18.0.5',
  proxy_enabled: false,
  proxy_trusts_remote: true,
  server_time: 0,
  forwarded: { ...fwd, ...f },
})
const none = { server: null, via: null }

describe('guessProxy', () => {
  it('follows the spec order', () => {
    expect(guessProxy(probe({ cf: true, server: 'traefik', port: '443' }), { server: 'nginx', via: null })).toBe('cloudflare')
    expect(guessProxy(probe({ server: 'a1b2', port: '443' }), { server: 'nginx', via: null })).toBe('traefik')
    // Via present: not Traefik.
    expect(guessProxy(probe({ server: 'a1b2', port: '443', via: '1.1 Caddy' }), { server: 'Caddy', via: null })).toBe('caddy')
    expect(guessProxy(probe(), { server: null, via: '1.1 Caddy' })).toBe('caddy')
    expect(guessProxy(probe(), { server: 'Caddy', via: null })).toBe('caddy')
    expect(guessProxy(probe(), { server: 'openresty', via: null })).toBe('npm')
    expect(guessProxy(probe(), { server: 'nginx/1.29.3', via: null })).toBe('nginx')
    expect(guessProxy(probe(), none)).toBe('unknown')
  })
  it('tells when nothing points to a proxy', () => {
    expect(looksDirect(probe(), none)).toBe(true)
    expect(looksDirect(probe({ for: '1.2.3.4' }), none)).toBe(false)
    expect(looksDirect(probe(), { server: 'nginx', via: null })).toBe(false)
  })
})
