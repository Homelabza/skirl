// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from 'vitest'
import {
  checkAddress,
  checkClock,
  checkHost,
  checkHttps,
  checkScheme,
  checkStream,
  checkVisitor,
  checkWebSocket,
  normaliseHost,
  type Probe,
  type View,
} from './checks.ts'

const https: View = { protocol: 'https:', host: 'notify.example.com', hostname: 'notify.example.com', origin: 'https://notify.example.com', secure: true }
const local: View = { protocol: 'http:', host: 'localhost:8080', hostname: 'localhost', origin: 'http://localhost:8080', secure: true }
const lan: View = { protocol: 'http:', host: '192.168.1.5:8080', hostname: '192.168.1.5', origin: 'http://192.168.1.5:8080', secure: false }

const fwd = { for: '', proto: '', host: '', port: '', server: '', real_ip: '', via: '', cf: false }
function probe(over: Partial<Probe> = {}, f: Partial<Probe['forwarded']> = {}): Probe {
  return {
    remote: '172.18.0.5',
    remote_kind: 'private',
    scheme_seen: 'http',
    host_seen: 'notify.example.com',
    visitor: '172.18.0.5',
    proxy_enabled: false,
    proxy_trusts_remote: true,
    server_time: 1_795_600_000,
    ...over,
    forwarded: { ...fwd, ...f },
  }
}

describe('https', () => {
  it('passes on HTTPS and on localhost, warns on plain HTTP elsewhere', () => {
    expect(checkHttps(https).status).toBe('pass')
    expect(checkHttps(local).status).toBe('pass')
    const r = checkHttps(lan)
    expect(r.status).toBe('warn')
    expect(r.means).toMatch(/phones and desktops cannot get notifications/)
  })
})

describe('address', () => {
  it('compares the origin with the stored public address', () => {
    expect(checkAddress(https, 'https://notify.example.com').status).toBe('pass')
    expect(checkAddress(https, 'https://Notify.Example.com').status).toBe('pass')
    const r = checkAddress(local, 'https://notify.example.com')
    expect(r.status).toBe('warn')
    expect(r.found).toBe('You opened Skirl at http://localhost:8080, but its public address is https://notify.example.com.')
    expect(checkAddress(https, '').status).toBe('warn')
  })
})

describe('host', () => {
  it('fails when the proxy rewrites Host', () => {
    expect(checkHost(https, probe()).status).toBe('pass')
    expect(checkHost(https, probe({ host_seen: 'notify.example.com:443' })).status).toBe('pass')
    const r = checkHost(https, probe({ host_seen: 'skirl:8080' }))
    expect(r.status).toBe('fail')
    expect(r.found).toBe('The server saw the address skirl:8080, not notify.example.com.')
  })
  it('counts the forwarded host only from a trusted proxy', () => {
    expect(checkHost(https, probe({ host_seen: 'skirl:8080' }, { host: 'notify.example.com' })).status).toBe('fail')
    expect(checkHost(https, probe({ host_seen: 'skirl:8080', proxy_enabled: true }, { host: 'notify.example.com' })).status).toBe('pass')
    expect(checkHost(https, probe({ host_seen: 'skirl:8080', proxy_enabled: true, proxy_trusts_remote: false }, { host: 'notify.example.com' })).status).toBe('fail')
  })
  it('keeps a non-default port', () => {
    const v: View = { ...https, host: 'notify.test:18443', origin: 'https://notify.test:18443' }
    expect(checkHost(v, probe({ host_seen: 'notify.test' })).status).toBe('fail')
    expect(checkHost(v, probe({ host_seen: 'notify.test:18443' })).status).toBe('pass')
    expect(normaliseHost('X.example:80', 'http:')).toBe('x.example')
  })
})

describe('scheme', () => {
  it('fails on HTTPS without a trusted X-Forwarded-Proto', () => {
    expect(checkScheme(https, probe({ scheme_seen: 'https' })).status).toBe('pass')
    const none = checkScheme(https, probe())
    expect(none.status).toBe('fail')
    expect(none.trust).toBeUndefined()
    expect(none.means).toMatch(/cookies are weaker and notification sign-up is refused/)
    // Sent but proxy mode off: the fix is "Trust this proxy".
    const untrusted = checkScheme(https, probe({}, { proto: 'https' }))
    expect(untrusted.status).toBe('fail')
    expect(untrusted.trust).toBe(true)
    expect(checkScheme(https, probe({ proxy_enabled: true }, { proto: 'https' })).status).toBe('pass')
    // The nearest proxy's value counts.
    expect(checkScheme(https, probe({ proxy_enabled: true }, { proto: 'https, http' })).status).toBe('fail')
  })
  it('has nothing to check on plain HTTP', () => {
    expect(checkScheme(local, probe()).status).toBe('pass')
  })
})

describe('visitor-address', () => {
  it('warns when a proxy sends no visitor address', () => {
    const r = checkVisitor(https, probe())
    expect(r.status).toBe('warn')
    expect(r.trust).toBeUndefined()
    expect(r.found).toBe('Every request seems to come from 172.18.0.5: the proxy does not pass on visitor addresses.')
  })
  it('offers to trust a proxy that sends one', () => {
    const r = checkVisitor(https, probe({}, { for: '203.0.113.9' }))
    expect(r.status).toBe('warn')
    expect(r.trust).toBe(true)
    expect(checkVisitor(https, probe({ proxy_enabled: true, visitor: '203.0.113.9' }, { for: '203.0.113.9' }))).toMatchObject({
      status: 'pass',
      found: 'The proxy passes on visitor addresses: the server sees you as 203.0.113.9.',
    })
    // A public proxy (Cloudflare without trust): offered too, with confirmation later.
    expect(checkVisitor(https, probe({ remote_kind: 'public', proxy_trusts_remote: false }, { for: '203.0.113.9' })).trust).toBe(true)
  })
  it('passes with no proxy: the same machine, or a public address', () => {
    expect(checkVisitor(local, probe({ remote: '127.0.0.1', remote_kind: 'loopback' })).status).toBe('pass')
    expect(checkVisitor(lan, probe({ remote: '203.0.113.9', remote_kind: 'public' })).status).toBe('pass')
  })
})

describe('websocket, stream and clock', () => {
  it('decides from the measurements', () => {
    expect(checkWebSocket(true).status).toBe('pass')
    expect(checkWebSocket(false).status).toBe('fail')
    expect(checkStream({ first: 80, second: 2090 }).status).toBe('pass')
    expect(checkStream({ first: 2050, second: 2060 })).toMatchObject({ status: 'fail', found: 'The two test events, sent 2 seconds apart, arrived together.' })
    expect(checkStream({ first: 1600, second: 3600 })).toMatchObject({ status: 'fail', found: 'The first test event took 1.6 seconds to arrive.' })
    expect(checkStream(null).status).toBe('fail')
    expect(checkClock(1_000_000, 1_000_000 + 4 * 60_000).status).toBe('pass')
    const c = checkClock(1_000_000, 1_000_000 - 7 * 60_000)
    expect(c.status).toBe('warn')
    expect(c.found).toMatch(/differ by 7 minutes; either may be the wrong one/)
  })
})
