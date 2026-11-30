// SPDX-License-Identifier: AGPL-3.0-only

// The connection checks the admin's browser runs (docs/specs/M5.md,
// section 3). The decisions are pure: what the server saw of a request
// (the probe) against what the browser sees.

export type CheckId = 'https' | 'address' | 'host' | 'scheme' | 'visitor-address' | 'websocket' | 'stream' | 'clock'
export type Status = 'pass' | 'warn' | 'fail' | 'skipped'

export type Probe = {
  remote: string
  remote_kind: 'private' | 'loopback' | 'public'
  scheme_seen: 'http' | 'https'
  host_seen: string
  forwarded: { for: string; proto: string; host: string; port: string; server: string; real_ip: string; via: string; cf: boolean }
  visitor: string
  proxy_enabled: boolean
  proxy_trusts_remote: boolean
  server_time: number
}

/** What the browser knows about itself. */
export type View = {
  protocol: string // location.protocol
  host: string // location.host
  hostname: string // location.hostname
  origin: string // location.origin
  secure: boolean // isSecureContext
}

export type Result = {
  id: CheckId
  status: Status
  /** One plain sentence: what was found. */
  found: string
  /** For warn and fail: what it means in practice. */
  means?: string
  /** Fixed in Skirl, not in the proxy: "Trust this proxy". */
  trust?: boolean
}

export function isLocalHost(hostname: string): boolean {
  const h = hostname.toLowerCase()
  return h === 'localhost' || h.endsWith('.localhost') || h === '[::1]' || h === '::1' || /^127\.\d+\.\d+\.\d+$/.test(h)
}

/** host[:port] without the scheme's default port, lowercased. */
export function normaliseHost(host: string, scheme: string): string {
  const h = host.trim().toLowerCase()
  const dflt = scheme.startsWith('https') ? ':443' : ':80'
  return h.endsWith(dflt) ? h.slice(0, -dflt.length) : h
}

/** The last value of a comma-separated forwarded header (the nearest proxy's). */
function lastValue(v: string): string {
  const parts = v.split(',')
  return (parts[parts.length - 1] ?? '').trim().toLowerCase()
}

/** Whether the server believes this request's forwarded headers. */
export function trusted(p: Probe): boolean {
  return p.proxy_enabled && p.proxy_trusts_remote
}

export function checkHttps(v: View): Result {
  if (v.protocol === 'https:' && v.secure) return { id: 'https', status: 'pass', found: 'This page is on HTTPS.' }
  if (v.secure) {
    return { id: 'https', status: 'pass', found: 'Plain HTTP on this computer counts as secure; phones and other computers need HTTPS.' }
  }
  return {
    id: 'https',
    status: 'warn',
    found: 'This page is on plain HTTP.',
    means: 'Skirl works on your network, but phones and desktops cannot get notifications.',
  }
}

export function checkAddress(v: View, baseURL: string): Result {
  if (baseURL && baseURL.toLowerCase() === v.origin.toLowerCase()) {
    return { id: 'address', status: 'pass', found: 'You opened Skirl at its public address.' }
  }
  return {
    id: 'address',
    status: 'warn',
    found: baseURL ? `You opened Skirl at ${v.origin}, but its public address is ${baseURL}.` : 'No public address is stored yet.',
    means: 'Links and the QR code point somewhere else.',
  }
}

export function checkHost(v: View, p: Probe): Result {
  const seen = trusted(p) && p.forwarded.host ? lastValue(p.forwarded.host) : p.host_seen
  const scheme = v.protocol
  if (normaliseHost(seen, scheme) === normaliseHost(v.host, scheme)) {
    return { id: 'host', status: 'pass', found: 'The server sees the address you use.' }
  }
  return {
    id: 'host',
    status: 'fail',
    found: `The server saw the address ${seen || '(none)'}, not ${v.host}.`,
    means: 'The proxy rewrites the Host header, so notification sign-up will be refused.',
  }
}

export function checkScheme(v: View, p: Probe): Result {
  if (v.protocol !== 'https:') return { id: 'scheme', status: 'pass', found: 'This page is not on HTTPS, so there is nothing to pass on.' }
  const proto = lastValue(p.forwarded.proto)
  if (p.scheme_seen === 'https' || (trusted(p) && proto === 'https')) {
    return { id: 'scheme', status: 'pass', found: 'The server knows you use HTTPS.' }
  }
  const means = 'Sign-in cookies are weaker and notification sign-up is refused.'
  if (proto === 'https') {
    return { id: 'scheme', status: 'fail', trust: true, means, found: 'The proxy says you use HTTPS, but proxy mode is off, so the server does not believe it.' }
  }
  return { id: 'scheme', status: 'fail', means, found: 'The proxy does not tell the server that you use HTTPS.' }
}

export function checkVisitor(v: View, p: Probe): Result {
  const means = "Everyone looks like one visitor, so one person's failed logins can lock everyone out."
  if (p.forwarded.for) {
    if (trusted(p)) {
      return { id: 'visitor-address', status: 'pass', found: `The proxy passes on visitor addresses: the server sees you as ${p.visitor}.` }
    }
    return {
      id: 'visitor-address',
      status: 'warn',
      trust: true,
      means,
      found: 'The proxy sends visitor addresses (X-Forwarded-For), but the server does not trust it yet.',
    }
  }
  if (p.remote_kind !== 'public' && !isLocalHost(v.hostname)) {
    return { id: 'visitor-address', status: 'warn', means, found: `Every request seems to come from ${p.remote}: the proxy does not pass on visitor addresses.` }
  }
  return { id: 'visitor-address', status: 'pass', found: 'The server sees your own address.' }
}

export function checkWebSocket(ok: boolean): Result {
  if (ok) return { id: 'websocket', status: 'pass', found: 'Live updates over WebSocket get through.' }
  return {
    id: 'websocket',
    status: 'fail',
    found: 'The WebSocket connection did not get through.',
    means: 'Live updates in ntfy-style clients that use WebSocket fail.',
  }
}

/** Timings of the two test events, in milliseconds from the request. */
export type StreamTiming = { first: number; second: number } | null

export function checkStream(t: StreamTiming): Result {
  const means = 'The proxy holds messages back: they show up late, or only on reload.'
  if (!t) return { id: 'stream', status: 'fail', means, found: 'The test stream did not come through.' }
  if (t.second - t.first < 1000) return { id: 'stream', status: 'fail', means, found: 'The two test events, sent 2 seconds apart, arrived together.' }
  if (t.first > 1500) {
    return { id: 'stream', status: 'fail', means, found: `The first test event took ${(t.first / 1000).toFixed(1)} seconds to arrive.` }
  }
  return { id: 'stream', status: 'pass', found: 'Messages stream through as they are sent.' }
}

const FIVE_MINUTES = 5 * 60 * 1000

/** serverMs: the probe's server_time; browserMs: the browser's clock then. */
export function checkClock(serverMs: number, browserMs: number): Result {
  const diff = Math.abs(serverMs - browserMs)
  if (diff <= FIVE_MINUTES) return { id: 'clock', status: 'pass', found: "The server's clock matches this browser's." }
  const minutes = Math.round(diff / 60000)
  return {
    id: 'clock',
    status: 'warn',
    found: `The server's clock and this browser's differ by ${minutes} minutes; either may be the wrong one.`,
    means: 'Push services reject requests signed with a wrong time.',
  }
}

/** The order the wizard lists the connection checks in. */
export const CONNECTION_CHECKS: CheckId[] = ['https', 'address', 'host', 'scheme', 'visitor-address', 'websocket', 'stream']
