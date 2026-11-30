// SPDX-License-Identifier: AGPL-3.0-only

// docs/specs/T3.md, item 19: with a token made, the Shell snippet works as
// copied, in a shell with no SKIRL_TOKEN set (as a new terminal or a cron job
// has); a SKIRL_TOKEN set in the environment is used instead. The snippet is
// run with this machine's sh and curl against a stand-in server that answers
// 403 without the token, as Skirl does. e2e/integrations.spec.ts runs it
// against Skirl, also without SKIRL_TOKEN.

import { execFile } from 'node:child_process'
import { createServer } from 'node:http'
import type { AddressInfo } from 'node:net'
import { describe, expect, it } from 'vitest'
import { SNIPPETS } from '../src/topic/snippets.ts'

describe('the Shell snippet', () => {
  it('sends the token as copied, and SKIRL_TOKEN from the environment instead when set', async () => {
    const seen: string[] = []
    const server = createServer((req, res) => {
      seen.push(req.headers.authorization ?? '')
      res.statusCode = ['Bearer tk_fromthesnippet', 'Bearer tk_fromtheenvironment'].includes(req.headers.authorization ?? '') ? 200 : 403
      req.resume()
      req.on('end', () => res.end('{}'))
    })
    await new Promise<void>((ok) => server.listen(0, '127.0.0.1', ok))
    try {
      const port = (server.address() as AddressInfo).port
      const shell = SNIPPETS.find((s) => s.id === 'shell')
      const r = shell?.render({ server: `http://127.0.0.1:${port}`, topic: 'backups', token: 'tk_fromthesnippet', username: 'ann' })
      const script = r?.kind === 'code' ? r.text : ''
      const env = Object.fromEntries(Object.entries(process.env).filter(([k]) => k !== 'SKIRL_TOKEN'))
      const sh = (extra: Record<string, string>) =>
        new Promise<number>((ok) => execFile('sh', ['-c', script], { env: { ...env, ...extra }, timeout: 10_000 }, (err) => ok(err ? Number(err.code ?? 1) : 0)))
      expect(await sh({}), 'as copied, with no SKIRL_TOKEN in the environment (curl exits 22 on a 403)').toBe(0)
      expect(await sh({ SKIRL_TOKEN: 'tk_fromtheenvironment' }), 'with SKIRL_TOKEN set').toBe(0)
      expect(seen).toEqual(['Bearer tk_fromthesnippet', 'Bearer tk_fromtheenvironment'])
    } finally {
      server.close()
    }
  })
})
