// SPDX-License-Identifier: AGPL-3.0-only

// What "Trust this proxy" saves (docs/specs/SEC2.md, AUTH2): the proxy the
// probe actually came through, as one address or as its network, never
// every private network. Before SEC2 the default list trusted
// 10/8, 172.16/12 and 192.168/16, so anything on the LAN or the proxy's
// Docker network could claim to be any visitor.

import { covers, parsePrefix, type Prefix } from './signOut.ts'

const PRIVATE_RANGES = ['10.0.0.0/8', '172.16.0.0/12', '192.168.0.0/16', 'fc00::/7'].map((r) => parsePrefix(r) as Prefix)
const IPV4_PRIVATE = PRIVATE_RANGES.slice(0, 3)
const DOCKER = parsePrefix('172.16.0.0/12') as Prefix

function inRange(range: Prefix, entry: string): boolean {
  const p = parsePrefix(entry)
  return !!p && covers(range, p)
}

/** Whether entry trusts a whole private network or more (the old default's ranges). */
function wide(entry: string): boolean {
  const p = parsePrefix(entry)
  return !!p && PRIVATE_RANGES.some((r) => covers(p, r))
}

/** Whether the list trusts every private IPv4 network, as the old default did (ratelimit.CoversPrivateNetworks). */
export function coversPrivateNetworks(list: string[]): boolean {
  const ps = list.map(parsePrefix).filter((p): p is Prefix => p !== null)
  return IPV4_PRIVATE.every((r) => ps.some((p) => covers(p, r)))
}

function v4(entry: string): number[] | null {
  const m = /^(\d+)\.(\d+)\.(\d+)\.(\d+)$/.exec(entry)
  return m ? m.slice(1).map(Number) : null
}

/**
 * The proxy's network, for a proxy whose address may change: a Docker
 * network (172.16.0.0/12, Docker's own pools, a /16 each) whole, another
 * private IPv4 network as its /24, an IPv6 ULA as its /64. null for this
 * machine and for a public address, which are trusted one by one.
 */
export function networkOf(remote: string): string | null {
  const a = v4(remote)
  if (a) {
    if (inRange(DOCKER, remote)) return `${a[0]}.${a[1]}.0.0/16`
    if (IPV4_PRIVATE.some((r) => inRange(r, remote))) return `${a[0]}.${a[1]}.${a[2]}.0/24`
    return null
  }
  if (inRange(PRIVATE_RANGES[3], remote)) {
    const p = parsePrefix(remote)
    if (!p) return null
    const net = p.addr >> 64n
    const groups = [48n, 32n, 16n, 0n].map((s) => ((net >> s) & 0xffffn).toString(16))
    return `${groups.join(':')}::/64`
  }
  return null
}

/** Which the wizard offers first: the network for what looks like a container (Docker's ranges), else the one address. */
export function defaultChoice(remote: string): 'address' | 'network' {
  return networkOf(remote) && inRange(DOCKER, remote) ? 'network' : 'address'
}

/**
 * The trusted list once entry (the proxy's address or network) is trusted:
 * every entry that trusts a whole private network goes, and entry joins
 * unless what is left already covers it. Everything else stays.
 */
export function narrowed(list: string[], entry: string): string[] {
  const kept = list.filter((e) => !wide(e))
  const p = parsePrefix(entry)
  if (!entry || !p) return kept
  const already = kept.some((e) => {
    const k = parsePrefix(e)
    return !!k && covers(k, p)
  })
  return already ? kept : [...kept, entry]
}
