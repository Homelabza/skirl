// SPDX-License-Identifier: AGPL-3.0-only

import { execFile } from 'node:child_process'
import { mkdirSync, writeFileSync } from 'node:fs'
import { createServer } from 'node:http'
import type { AddressInfo } from 'node:net'
import { promisify } from 'node:util'
import AxeBuilder from '@axe-core/playwright'
import { type APIRequestContext, type BrowserContext, type Page, test as base, expect } from '@playwright/test'

export const ADMIN = { username: 'ops', password: process.env.SKIRL_E2E_SECRET ?? '' }
export const BASE = `http://127.0.0.1:${process.env.SKIRL_E2E_PORT ?? 18480}`

/**
 * Records console errors, uncaught exceptions, Content-Security-Policy
 * violations, Permissions-Policy warnings and dialogs on every page of a
 * context, so a CSP the UI library does not fit is noticed.
 */
export async function watch(context: BrowserContext): Promise<string[]> {
  const problems: string[] = []
  await context.addInitScript(() => {
    document.addEventListener('securitypolicyviolation', (e) => console.error(`CSP violation: ${e.violatedDirective} ${e.blockedURI}`))
  })
  const attach = (p: Page) => {
    p.on('console', (m) => {
      // A refused request (401 after signing out, say) is expected.
      if (m.type() === 'error' && !/Failed to load resource/.test(m.text())) problems.push(m.text())
      // A header the browser does not understand is only a warning: a
      // Permissions-Policy feature Chromium removed (browsing-topics, RC1).
      // Not web-share: Chromium knows it only in builds that have Web Share
      // (it depends on the WebShare feature), not in the headless shell most
      // projects use; where it is known it must stay off.
      if (m.type() === 'warning' && /Permissions-Policy/.test(m.text()) && !/feature: 'web-share'/.test(m.text())) problems.push(m.text())
    })
    p.on('pageerror', (e) => problems.push(String(e)))
    p.on('dialog', (d) => {
      problems.push(`dialog opened: ${d.type()}`)
      void d.dismiss()
    })
  }
  context.pages().forEach(attach)
  context.on('page', attach)
  return problems
}

/** Every test's own context is watched; a problem fails the test. */
export const test = base.extend<{ watched: void }>({
  watched: [
    async ({ context }, use) => {
      const problems = await watch(context)
      await use()
      expect(problems, 'console errors, CSP violations or dialogs').toEqual([])
    },
    { auto: true },
  ],
})

export { expect }

export async function signIn(page: Page, user = ADMIN) {
  await page.goto('/login')
  await page.getByLabel('Username', { exact: true }).fill(user.username)
  await page.getByLabel('Password', { exact: true }).fill(user.password)
  await page.getByRole('button', { name: 'Sign in' }).click()
  await expect(page).toHaveURL(/\/inbox/)
}

/** A token for the signed-in user (the page's session), never printed. */
export async function createToken(request: APIRequestContext, name: string, opts: { topic?: string; read?: boolean } = {}) {
  const res = await request.post('/api/v1/tokens', {
    data: { name, topic: opts.topic ?? '', can_read: opts.read ?? false, can_publish: true },
  })
  expect(res.status(), 'create token').toBe(201)
  const body = (await res.json()) as { token: string }
  return body.token
}

const run = promisify(execFile)

/**
 * Publishes with curl, as a script would. Headers are curl -H values. The
 * token is passed in an argument but never printed: on failure only
 * curl's own error is shown.
 */
export async function curlPublish(token: string, topic: string, body: string, headers: Record<string, string> = {}) {
  return curl(['-H', `Authorization: Bearer ${token}`], topic, body, headers)
}

/** curl -u user:password, as in the acceptance line. Never printed. */
export async function curlPublishBasic(user: { username: string; password: string }, topic: string, body: string) {
  return curl(['-u', `${user.username}:${user.password}`], topic, body, {})
}

async function curl(auth: string[], topic: string, body: string, headers: Record<string, string>) {
  const args = ['-sS', '--fail-with-body', ...auth]
  for (const [k, v] of Object.entries(headers)) args.push('-H', `${k}: ${v}`)
  args.push('--data-binary', body, `${BASE}/${topic}`)
  try {
    const { stdout } = await run('curl', args)
    return JSON.parse(stdout) as { id: string }
  } catch (err) {
    const e = err as { code?: number; stderr?: string; stdout?: string }
    throw new Error(`curl failed (exit ${e.code}): ${e.stderr ?? ''} ${e.stdout ?? ''}`)
  }
}

/** The row of a message, found by text in its title. */
export function row(page: Page, title: string | RegExp) {
  return page.locator('article.row').filter({ has: page.getByRole('heading', { name: title }) })
}

/** axe on the page: no serious or critical findings; a summary is kept. */
export async function axe(page: Page, what: string) {
  const results = await new AxeBuilder({ page }).analyze()
  const bad = results.violations.filter((v) => v.impact === 'serious' || v.impact === 'critical')
  const all = results.violations.map((v) => `${v.impact} ${v.id} (${v.nodes.length})`)
  const summary = JSON.stringify({ page: what, violations: all, passes: results.passes.length }, null, 2)
  await test.info().attach(`axe ${what}`, { body: summary, contentType: 'application/json' })
  mkdirSync('e2e-results/axe', { recursive: true })
  writeFileSync(`e2e-results/axe/${what.replace(/[^a-z0-9]+/gi, '-')}.json`, summary)
  expect(
    bad.map((v) => `${v.impact} ${v.id}: ${v.help} — ${v.nodes.map((n) => n.target.join(' ')).join(', ')}`),
    `axe on ${what}`,
  ).toEqual([])
}

/** A request the local endpoint received. */
export type Received = { method: string; path: string; headers: Record<string, string | string[] | undefined>; body: string }

/**
 * A local HTTP endpoint for http actions (docs/specs/M6b.md, section 5).
 * Paths: /ok answers 200 with CORS for Skirl's address, /nocors 200 without
 * CORS, /fail 500 with CORS. Preflights (OPTIONS) are answered and not
 * recorded.
 */
export async function startEndpoint(origin = BASE): Promise<{ url: string; received: Received[]; close: () => Promise<void> }> {
  const received: Received[] = []
  const server = createServer((req, res) => {
    const chunks: Buffer[] = []
    req.on('data', (c: Buffer) => chunks.push(c))
    req.on('end', () => {
      const path = req.url ?? '/'
      const cors = path !== '/nocors'
      if (cors) {
        res.setHeader('Access-Control-Allow-Origin', origin)
        res.setHeader('Access-Control-Allow-Methods', 'GET, POST, PUT, DELETE')
        res.setHeader('Access-Control-Allow-Headers', 'X-Token, Content-Type')
      }
      if (req.method === 'OPTIONS') {
        res.writeHead(204).end()
        return
      }
      received.push({ method: req.method ?? '', path, headers: req.headers, body: Buffer.concat(chunks).toString() })
      res.writeHead(path === '/fail' ? 500 : 200, { 'Content-Type': 'text/plain' }).end('ok')
    })
  })
  await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve))
  const { port } = server.address() as AddressInfo
  return { url: `http://127.0.0.1:${port}`, received, close: () => new Promise((resolve) => server.close(() => resolve())) }
}
