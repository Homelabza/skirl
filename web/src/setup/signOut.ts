// SPDX-License-Identifier: AGPL-3.0-only

// Which proxy changes sign people out (docs/specs/T3.md, item 3). Over
// HTTPS through a trusted proxy the session cookie is __Host-skirl_session;
// once the proxy is no longer believed, the same browser counts as plain
// HTTP and Skirl looks for skirl_session, which it does not have
// (internal/api/native.go, cookieName). Turning proxy mode on, or trusting
// more, signs nobody out: a sign-in over what looked like plain HTTP set
// both cookies.

type Proxy = { enabled: boolean; trusted: string[] }

export type Prefix = { v6: boolean; addr: bigint; bits: number }

function parseV4(s: string): bigint | null {
  const parts = s.split('.')
  if (parts.length !== 4) return null
  let n = 0n
  for (const p of parts) {
    if (!/^\d{1,3}$/.test(p) || Number(p) > 255) return null
    n = (n << 8n) | BigInt(Number(p))
  }
  return n
}

function parseV6(s: string): bigint | null {
  let text = s.toLowerCase().replace(/%.*$/, '')
  // An IPv4 tail (::ffff:10.0.0.1) is two groups.
  const v4 = /(\d+\.\d+\.\d+\.\d+)$/.exec(text)
  if (v4) {
    const n = parseV4(v4[1])
    if (n === null) return null
    text = text.slice(0, -v4[1].length) + `${(n >> 16n).toString(16)}:${(n & 0xffffn).toString(16)}`
  }
  const halves = text.split('::')
  if (halves.length > 2) return null
  const groups = (h: string) => (h === '' ? [] : h.split(':'))
  const head = groups(halves[0])
  const tail = halves.length === 2 ? groups(halves[1]) : []
  const fill = 8 - head.length - tail.length
  if (halves.length === 1 ? fill !== 0 : fill < 1) return null
  let n = 0n
  for (const g of [...head, ...Array<string>(halves.length === 2 ? fill : 0).fill('0'), ...tail]) {
    if (!/^[0-9a-f]{1,4}$/.test(g)) return null
    n = (n << 16n) | BigInt(parseInt(g, 16))
  }
  return n
}

/** "10.0.0.0/8", "172.18.0.5", "fc00::/7" as a prefix; null when unreadable. */
export function parsePrefix(entry: string): Prefix | null {
  const [a, b, extra] = entry.trim().split('/')
  if (extra !== undefined || a === undefined) return null
  const v6 = a.includes(':')
  const addr = v6 ? parseV6(a) : parseV4(a)
  const width = v6 ? 128 : 32
  const bits = b === undefined ? width : /^\d{1,3}$/.test(b) ? Number(b) : NaN
  if (addr === null || !(bits >= 0 && bits <= width)) return null
  return { v6, addr, bits }
}

/** Whether outer holds every address of inner. */
export function covers(outer: Prefix, inner: Prefix): boolean {
  if (outer.v6 !== inner.v6 || outer.bits > inner.bits) return false
  const shift = BigInt((outer.v6 ? 128 : 32) - outer.bits)
  return outer.addr >> shift === inner.addr >> shift
}

/**
 * The entries of the trusted list that the new settings no longer trust:
 * all of them when proxy mode goes off. An entry or a new list that cannot
 * be read counts as no longer trusted, so the question is asked.
 */
export function noLongerTrusted(before: Proxy, after: Proxy): string[] {
  if (!before.enabled) return []
  if (!after.enabled) return before.trusted
  const now = after.trusted.map(parsePrefix)
  return before.trusted.filter((entry) => {
    const p = parsePrefix(entry)
    return !p || !now.some((n) => n !== null && covers(n, p))
  })
}

const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`

/** What the question before such a save says; signedIn is null when it could not be counted. */
export function signOutText(before: Proxy, after: Proxy, signedIn: { people: number; sessions: number } | null): string {
  const who = signedIn ? `${plural(signedIn.people, 'person is', 'people are')} signed in now.` : 'Skirl could not count who is signed in.'
  const what = !after.enabled
    ? 'Turning proxy mode off signs out everyone who uses Skirl over HTTPS through the proxy'
    : `No longer trusting ${noLongerTrusted(before, after).join(', ')} signs out everyone who uses Skirl over HTTPS through it`
  return `${who} ${what}: they will have to sign in again, on every browser and phone. This browser stays signed in.`
}
