// SPDX-License-Identifier: AGPL-3.0-only

// What to change in the proxy for each failed check: one table keyed by
// proxy and check (docs/specs/M5.md, section 4). Every snippet here is
// exercised against the real proxy in web/e2e/proxies.spec.ts; the two
// "note only" entries (Nginx Proxy Manager, Cloudflare) have none.

import type { CheckId, Result } from './checks.ts'
import type { ProxyKind } from './proxy.ts'

export type Snippet = {
  /** Shown above the code: proxy and place, e.g. "nginx · location /". */
  title: string
  text: string
}

export type Fix = {
  /** A sentence before the snippets. */
  note?: string
  snippets: Snippet[]
  /** Behind "Show full example". */
  full?: Snippet
  /** For an unknown proxy: what any proxy must do. */
  must?: string[]
}

/** Checks a proxy setting can fix. */
export const PROXY_CHECKS: CheckId[] = ['host', 'scheme', 'visitor-address', 'websocket', 'stream']

/**
 * nginx's lines, in the order they are shown, with the checks each one
 * fixes. Lines no check needs appear only in the full example.
 */
export const NGINX_LINES: { line: string; checks: CheckId[] }[] = [
  { line: 'proxy_http_version 1.1;', checks: ['websocket'] },
  // $http_host, not $host: $host drops the port, so behind a proxy on any
  // port but 443 the server would see another address than the browser's
  // (found by web/e2e/proxies.spec.ts). On 443 both are the same.
  { line: 'proxy_set_header Host $http_host;', checks: ['host'] },
  { line: 'proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;', checks: ['visitor-address'] },
  { line: 'proxy_set_header X-Forwarded-Proto $scheme;', checks: ['scheme'] },
  { line: 'proxy_set_header Upgrade $http_upgrade;', checks: ['websocket'] },
  { line: 'proxy_set_header Connection "upgrade";', checks: ['websocket'] },
  { line: 'proxy_buffering off;', checks: ['stream'] },
  { line: 'proxy_read_timeout 300s;', checks: [] },
  // nginx refuses a body over 1 MB with a 413 of its own unless told
  // otherwise; 0 lets Skirl's limits decide (Largest file, 15 MB unless
  // changed, and any size an admin sets). proxies.spec.ts uploads through it.
  { line: 'client_max_body_size 0;', checks: [] },
]

/**
 * nginx's log lines, in the server block: none of its logs for Skirl's site.
 * Senders that cannot send a header put the token in the address (?auth=),
 * the service worker's receipts carry theirs in the path, and a file's link
 * is all a download needs. nginx's access log writes each request line
 * whole, and its error log adds the request line (path, query and all), the
 * upstream address, Host and Referer to every error about a request, at
 * every level (ngx_http_log_error_handler): crit too, for a disk that is
 * full or a TLS write that fails. So the error log goes nowhere (AUTH6 in
 * docs/security/review-2026-11.md, RC1 1.1). In the server block, not only
 * in location /, because a request that fails before nginx picks its
 * location (a bad request, a TLS error) goes to the server's error log.
 * Skirl logs every request itself, without them. web/tools/proxyLogs.test.ts
 * reads every file in deploy/ for it, and proxies.spec.ts looks in the real
 * nginx's logs.
 */
export const NGINX_LOG_LINES: string[] = [
  "# nginx's logs would keep each address whole (?auth= tokens, receipt tokens, file links), its error log at every level; Skirl logs every request itself, without them.",
  'access_log off;',
  'error_log /dev/null;',
]

/** The placeholder for where Skirl listens, as the proxy reaches it. */
export const SKIRL_ADDRESS = '<skirl-host>:8080'

/** The nginx lines the failed checks need, in table order. */
export function nginxLines(failed: CheckId[]): string[] {
  return NGINX_LINES.filter((l) => l.checks.some((c) => failed.includes(c))).map((l) => l.line)
}

export function nginxFull(): Snippet {
  const body = NGINX_LINES.map((l) => `    ${l.line}`).join('\n')
  return { title: 'nginx · server block', text: `${NGINX_LOG_LINES.join('\n')}\nlocation / {\n    proxy_pass http://${SKIRL_ADDRESS};\n${body}\n}` }
}

/**
 * Caddy writes no access log unless told to, but its error log names each
 * request that fails with a 5xx (Skirl restarting, a timeout): its address
 * whole, and its headers, of which Caddy hides only Authorization, Cookie
 * and their proxy forms (not X-Setup-Token, nor ntfy's X-Token). The global
 * options' filter cuts the address as Skirl's own log does (api.LogPath):
 * a receipt token goes, a file's id keeps its first 6 characters, the query
 * goes, each marked by "…"; and the headers go (AUTH6, RC1 1.1). One
 * regexp, not multi_regexp, which only Caddy 2.11 and later have. `wrap
 * json` is Caddy's own format when not on a terminal; Caddy 2.6, which
 * Ubuntu 24.04 and 26.04 ship, needs it named.
 */
export const CADDY_LOG_LINES = [
  '{',
  "\t# Caddy's error log would name each failed request whole: cut receipt tokens, file ids and the query (?auth=) out of its address, and drop its headers.",
  '\tlog default {',
  '\t\tformat filter {',
  '\t\t\twrap json',
  '\t\t\tfields {',
  '\t\t\t\trequest>uri regexp "(/receipts/+)[^/?]+|(/files?/+[^/?]{6})[^/?]+|(\\?).*" "${1}${2}${3}…"',
  '\t\t\t\trequest>headers delete',
  '\t\t\t}',
  '\t\t}',
  '\t}',
  '}',
]

export function caddyFull(hostname: string): Snippet {
  return { title: 'Caddy · Caddyfile', text: `${CADDY_LOG_LINES.join('\n')}\n\n${hostname} {\n\treverse_proxy ${SKIRL_ADDRESS}\n}` }
}

export function traefikFull(hostname: string): Snippet {
  return {
    title: 'Traefik · dynamic configuration file',
    text: [
      'http:',
      '  routers:',
      '    skirl:',
      `      rule: Host(\`${hostname}\`)`,
      '      service: skirl',
      '      tls: {}',
      '    skirl-http:',
      `      rule: Host(\`${hostname}\`)`,
      '      entryPoints:',
      '        - web',
      '      middlewares:',
      '        - skirl-https',
      '      service: skirl',
      '  middlewares:',
      '    skirl-https:',
      '      redirectScheme:',
      '        scheme: https',
      '        permanent: true',
      '  services:',
      '    skirl:',
      '      loadBalancer:',
      '        servers:',
      `          - url: http://${SKIRL_ADDRESS}`,
    ].join('\n'),
  }
}

export function traefikTrusted(): Snippet {
  return {
    title: 'Traefik · static configuration, the entry point Skirl is on',
    text: ['entryPoints:', '  <entry point>:', '    forwardedHeaders:', '      trustedIPs:', '        - <address of the proxy in front>'].join('\n'),
  }
}

export const MUST: string[] = [
  'Pass the Host header on unchanged.',
  'Send X-Forwarded-For, X-Forwarded-Proto and X-Forwarded-Host.',
  'Allow WebSocket upgrades.',
  'Not buffer responses.',
  'Keep idle connections open for at least 60 seconds.',
]

/** The checks among results that a proxy setting fixes (not "Trust this proxy"). */
export function proxyFailures(results: Result[]): CheckId[] {
  return results.filter((r) => r.status !== 'pass' && r.status !== 'skipped' && !r.trust && PROXY_CHECKS.includes(r.id)).map((r) => r.id)
}

/** What to show for these failed checks behind this proxy; null when nothing. */
export function fixFor(proxy: ProxyKind, failed: CheckId[], hostname: string): Fix | null {
  if (failed.length === 0) return null
  switch (proxy) {
    case 'nginx':
      return {
        note:
          'Add these lines to the location / block of the server block, reload nginx, then test again.' +
          (failed.includes('stream') ? ' If the block already says proxy_buffering on, change that line instead.' : ''),
        snippets: [{ title: 'nginx · location /', text: nginxLines(failed).join('\n') }],
        full: nginxFull(),
      }
    case 'npm':
      return {
        note: 'In Nginx Proxy Manager, edit the proxy host and switch on Websockets Support. If a check still fails, the nginx lines below go in its Advanced box.',
        snippets: [{ title: 'Nginx Proxy Manager · Advanced', text: nginxLines(failed).join('\n') }],
      }
    case 'cloudflare':
      return failed.includes('websocket')
        ? { note: 'In Cloudflare, WebSockets must be on for this domain (Network settings). There is nothing to paste.', snippets: [] }
        : { note: 'Cloudflare passes all of this on. If a check still fails, the proxy behind Cloudflare needs the fix: pick it under "Show for another proxy".', snippets: [] }
    case 'caddy':
      return { note: 'This is all Caddy needs, and it passes everything on. If a check still fails, another proxy is probably in front of Caddy.', snippets: [], full: caddyFull(hostname) }
    case 'traefik':
      if (failed.includes('scheme') || failed.includes('visitor-address')) {
        return {
          note: 'Traefik sits behind another proxy whose forwarded headers it replaces. Trust that proxy on the entry point, restart Traefik, then test again.',
          snippets: [traefikTrusted()],
          full: traefikFull(hostname),
        }
      }
      return { note: 'A router and a service like this are all Traefik needs. If a check still fails, another proxy is probably in front of Traefik.', snippets: [], full: traefikFull(hostname) }
    case 'unknown':
      return { snippets: [], must: MUST }
  }
}
