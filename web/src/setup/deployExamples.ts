// SPDX-License-Identifier: AGPL-3.0-only

// The reverse-proxy examples in deploy/ (docs/specs/R1.md, section 3), made
// from the wizard's fix table (fixes.ts): the same snippets
// web/e2e/proxies.spec.ts runs against real nginx, Caddy and Traefik, with
// an example host name and Skirl on this machine. deployExamples.test.ts
// fails when a file in deploy/ differs; npm run deploy-examples rewrites them.

import { caddyFull, NGINX_LOG_LINES, nginxFull, SKIRL_ADDRESS, traefikFull } from './fixes.ts'

export const EXAMPLE_HOST = 'notify.example.com'
/** Skirl as the proxy reaches it in the examples: on the same machine. */
export const EXAMPLE_UPSTREAM = '127.0.0.1:8080'

/** nginx's server block around the table's log lines and location block, as the proxy tests run it. */
export function nginxServer(host: string, upstream: string, cert: string, key: string): string {
  const full = nginxFull().text.replace(SKIRL_ADDRESS, upstream)
  return ['server {', '    listen 443 ssl;', `    server_name ${host};`, `    ssl_certificate ${cert};`, `    ssl_certificate_key ${key};`, ...full.split('\n').map((l) => `    ${l}`), '}', ''].join(
    '\n',
  )
}

/**
 * nginx's port-80 server: every plain-HTTP request goes to the same
 * address on HTTPS (SEC1 DEPLOY3), and nothing is logged, since the
 * address may carry ?auth=, a receipt token or a file link (AUTH6, RC1
 * 1.1; fixes.ts, NGINX_LOG_LINES). $host, not $http_host: the HTTPS
 * address is on the usual port whatever port this request came to.
 */
export function nginxRedirect(host: string): string {
  return [
    'server {',
    '    listen 80;',
    `    server_name ${host};`,
    '    # Plain HTTP: the same address on HTTPS. Nothing logged, as below.',
    ...NGINX_LOG_LINES.slice(1).map((l) => `    ${l}`),
    '    return 301 https://$host$request_uri;',
    '}',
    '',
  ].join('\n')
}

/** What the examples say about HSTS (docs/help/admin-settings.md, HTTPS only). */
const hsts = 'HSTS: none here. Skirl sends it itself once you turn on Admin → Settings → HTTPS only, and turning it off there undoes it.'

const header = (lines: string[]) => lines.map((l) => (l ? `# ${l}` : '#')).join('\n') + '\n'

/** Where the file comes from, in words the person has: no path in the repository (tools/deployExamples.test.ts). */
const made = 'Made from the setup wizard\'s fix table and tested against the real proxy in Skirl\'s CI.'

/** deploy/<path> → its content. */
export const DEPLOY_FILES: Record<string, string> = {
  'nginx/skirl.conf':
    header([
      'nginx in front of Skirl. Put this in /etc/nginx/conf.d/ (or a sites-available file),',
      `change ${EXAMPLE_HOST} and the certificate paths, then: nginx -t && nginx -s reload`,
      `Skirl listens on ${EXAMPLE_UPSTREAM} (skirl serve --listen ${EXAMPLE_UPSTREAM}).`,
      made,
      'Then run the wizard\'s connection test: it says what is wrong if anything is.',
      hsts,
    ]) +
    '\n' +
    nginxRedirect(EXAMPLE_HOST) +
    '\n' +
    nginxServer(EXAMPLE_HOST, EXAMPLE_UPSTREAM, `/etc/letsencrypt/live/${EXAMPLE_HOST}/fullchain.pem`, `/etc/letsencrypt/live/${EXAMPLE_HOST}/privkey.pem`),
  'caddy/Caddyfile':
    header([
      'Caddy in front of Skirl: this is all it needs. Caddy gets the certificate itself,',
      'and answers plain HTTP on port 80 with a redirect to the same address on HTTPS.',
      `Change ${EXAMPLE_HOST}, then: caddy reload --config /etc/caddy/Caddyfile`,
      `Skirl listens on ${EXAMPLE_UPSTREAM} (skirl serve --listen ${EXAMPLE_UPSTREAM}).`,
      made,
      hsts,
    ]) +
    '\n' +
    caddyFull(EXAMPLE_HOST).text.replace(SKIRL_ADDRESS, EXAMPLE_UPSTREAM) +
    '\n',
  'traefik/skirl.yml':
    header([
      'Traefik in front of Skirl: a router and a service for the file provider',
      '(providers.file in the static configuration). Change the host name; add a',
      'certificate resolver to tls: if Traefik should get the certificate.',
      'skirl-http sends plain HTTP on the entry point web (port 80) to the same address',
      'on HTTPS; leave it out if that entry point redirects already (http.redirections).',
      `Skirl listens on ${EXAMPLE_UPSTREAM} (skirl serve --listen ${EXAMPLE_UPSTREAM}); in Docker, use its service name.`,
      made,
      hsts,
    ]) +
    '\n' +
    traefikFull(EXAMPLE_HOST).text.replace(SKIRL_ADDRESS, EXAMPLE_UPSTREAM) +
    '\n',
}
