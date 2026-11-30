// SPDX-License-Identifier: AGPL-3.0-only
// Starts skirl on 127.0.0.1:<port> with a new, empty data dir, removed on
// exit. Playwright runs it as the web server and stops it at the end.
import { spawn } from 'node:child_process'
import { mkdirSync, mkdtempSync, openSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'

const port = process.argv[2] ?? '18480'
const bin = resolve(process.env.SKIRL_BIN ?? '../skirl-e2e')
const dir = mkdtempSync(join(tmpdir(), 'skirl-e2e-'))
mkdirSync('e2e-results', { recursive: true })
const log = openSync('e2e-results/server.log', 'w')
// --no-rate-limit: every test browser is 127.0.0.1, one visitor to the
// limiter, and the suite makes more anonymous requests than ntfy's 60. The
// failed-login limit still applies.
// The setup token the tests make the first admin with (playwright.config.ts).
const env = { ...process.env, SKIRL_SETUP_TOKEN: process.env.SKIRL_E2E_SETUP_TOKEN ?? '' }
const child = spawn(bin, ['serve', '--listen', `127.0.0.1:${port}`, '--data-dir', dir, '--no-rate-limit'], { stdio: ['ignore', log, log], env })
child.on('error', (err) => {
  console.error(`could not start ${bin}: ${err.message} (build it with make e2e, or set SKIRL_BIN)`)
  process.exit(1)
})
const stop = () => {
  child.kill('SIGTERM')
}
child.on('exit', (code) => {
  rmSync(dir, { recursive: true, force: true })
  process.exit(code ?? 0)
})
process.on('SIGTERM', stop)
process.on('SIGINT', stop)
