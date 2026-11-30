// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from 'vitest'
import type { Result } from './checks.ts'
import { CADDY_LOG_LINES, fixFor, MUST, nginxFull, nginxLines, proxyFailures } from './fixes.ts'

describe('nginx lines', () => {
  it('shows only the lines the failed checks need, in table order', () => {
    expect(nginxLines(['websocket'])).toEqual(['proxy_http_version 1.1;', 'proxy_set_header Upgrade $http_upgrade;', 'proxy_set_header Connection "upgrade";'])
    expect(nginxLines(['visitor-address', 'host'])).toEqual(['proxy_set_header Host $http_host;', 'proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;'])
    expect(nginxLines(['stream'])).toEqual(['proxy_buffering off;'])
    expect(nginxLines(['host', 'scheme', 'visitor-address', 'websocket'])).toHaveLength(6)
  })
  it('puts every line in the full example', () => {
    const full = nginxFull().text
    for (const l of nginxLines(['host', 'scheme', 'visitor-address', 'websocket', 'stream'])) expect(full).toContain(l)
    expect(full).toContain('proxy_read_timeout 300s;')
    // Uploads over nginx's 1 MB: Skirl's own limit decides.
    expect(full).toContain('client_max_body_size 0;')
    // The log lines first, in the server block; then location /.
    expect(full).toMatch(/\naccess_log off;\nerror_log \/dev\/null;\nlocation \/ \{\n {4}proxy_pass http:\/\/<skirl-host>:8080;/)
    expect(full.slice(full.indexOf('location /'))).not.toContain('_log')
  })
})

describe('fixFor', () => {
  const r = (id: Result['id'], status: Result['status'], trust?: boolean): Result => ({ id, status, found: '', trust })
  it('leaves out passes, skips, "Trust this proxy" and checks no proxy fixes', () => {
    expect(proxyFailures([r('host', 'fail'), r('scheme', 'fail', true), r('websocket', 'pass'), r('https', 'warn'), r('stream', 'skipped')])).toEqual(['host'])
  })
  it('picks the entry for the proxy', () => {
    expect(fixFor('nginx', [], 'x')).toBeNull()
    expect(fixFor('nginx', ['websocket'], 'x')?.snippets[0]).toEqual({ title: 'nginx · location /', text: nginxLines(['websocket']).join('\n') })
    expect(fixFor('caddy', ['host'], 'notify.example.com')?.full?.text).toBe(`${CADDY_LOG_LINES.join('\n')}\n\nnotify.example.com {\n\treverse_proxy <skirl-host>:8080\n}`)
    // AUTH6, RC1 1.1: the full example cuts the secrets out of Caddy's error
    // log and drops its headers, and turns nginx's two logs off (what each
    // does: web/tools/proxyLogs.test.ts).
    expect(CADDY_LOG_LINES.join('\n')).toContain('request>uri regexp "')
    expect(CADDY_LOG_LINES.join('\n')).toContain('request>headers delete')
    expect(nginxFull().text).toContain('access_log off;')
    expect(nginxFull().text).toContain('error_log /dev/null;')
    expect(nginxLines(['host', 'scheme', 'visitor-address', 'websocket', 'stream']).join('\n')).not.toContain('_log')
    expect(fixFor('caddy', ['host'], 'x')?.note).toMatch(/another proxy is probably in front of Caddy/)
    expect(fixFor('traefik', ['scheme'], 'x')?.snippets[0].text).toContain('trustedIPs')
    expect(fixFor('traefik', ['websocket'], 'x')?.snippets).toEqual([])
    expect(fixFor('traefik', ['websocket'], 'notify.example.com')?.full?.text).toContain('rule: Host(`notify.example.com`)')
    expect(fixFor('cloudflare', ['websocket'], 'x')).toEqual({ note: expect.stringMatching(/WebSockets must be on/), snippets: [] })
    expect(fixFor('npm', ['websocket'], 'x')?.note).toMatch(/Websockets Support/)
    expect(fixFor('unknown', ['stream'], 'x')).toEqual({ snippets: [], must: MUST })
  })
})
