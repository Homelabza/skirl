// SPDX-License-Identifier: AGPL-3.0-only

// Which reverse proxy is in front, guessed from what it adds to the
// request and the response (docs/specs/M5.md, section 4). The admin can
// correct the guess.

import type { Probe } from './checks.ts'

export type ProxyKind = 'cloudflare' | 'traefik' | 'caddy' | 'npm' | 'nginx' | 'unknown'

export const PROXY_NAMES: Record<ProxyKind, string> = {
  cloudflare: 'Cloudflare',
  traefik: 'Traefik',
  caddy: 'Caddy',
  npm: 'Nginx Proxy Manager',
  nginx: 'nginx',
  unknown: 'your proxy',
}

/** The kinds the "Show for another proxy" picker offers. */
export const PICKABLE: ProxyKind[] = ['nginx', 'caddy', 'traefik', 'npm', 'cloudflare', 'unknown']

/** Response headers of the probe. */
export type ResponseHeaders = { server: string | null; via: string | null }

export function guessProxy(p: Probe, h: ResponseHeaders): ProxyKind {
  const server = h.server ?? ''
  const via = h.via ?? ''
  if (p.forwarded.cf) return 'cloudflare'
  if (p.forwarded.server && p.forwarded.port && !p.forwarded.via) return 'traefik'
  if (/caddy/i.test(via) || /caddy/i.test(server)) return 'caddy'
  if (/openresty/i.test(server)) return 'npm'
  if (/nginx/i.test(server)) return 'nginx'
  return 'unknown'
}

/** No proxy at all, as far as can be seen: nothing forwarded, nothing added. */
export function looksDirect(p: Probe, h: ResponseHeaders): boolean {
  const f = p.forwarded
  return !h.server && !h.via && !f.for && !f.proto && !f.host && !f.server && !f.via && !f.cf
}
