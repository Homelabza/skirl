// SPDX-License-Identifier: AGPL-3.0-only

// No end-to-end test contacts anything outside this machine (RC1 review,
// item 12). Three guards write to one record, and the global teardown
// (offline.setup.ts) fails the run when it holds a line:
// - every Skirl the tests start, the e2epush build, refuses any name but
//   localhost and any address that is not loopback, and writes the attempt
//   to SKIRL_TEST_OFFLINE (internal/push/offline.go);
// - every Chromium the tests launch (offlineArgs) sends whatever is not
//   for this machine, or for a name a test maps to it, to a sink on
//   127.0.0.1 that refuses it and writes it down, and resolves no other
//   name: nothing it fetches, a page's or its own, leaves;
// - every Node process of the run (the workers, so the specs' own code,
//   and the servers they start) refuses a connection to anything but this
//   machine's own addresses and writes it down (offlineNode.mjs).
// The containers some projects run, and the programs the specs start
// (curl, Python, Docker), are outside these guards: CONTRIBUTING.md says
// how they are kept local.

import { appendFileSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs'
import { createServer } from 'node:http'
import { resolve } from 'node:path'

/**
 * Sets the run's environment, once, in playwright.config.ts: the workers
 * and every process the tests start inherit it. The record is new for each
 * run (the runner's pid), so a server started before the global setup
 * writes to the same one.
 */
export function offlineEnv() {
  mkdirSync('e2e-results', { recursive: true })
  process.env.SKIRL_TEST_OFFLINE ??= resolve(`e2e-results/outside-${process.pid}.log`)
  process.env.SKIRL_E2E_SINK_PORT ??= '18499'
  const hook = `--import=${new URL('offlineNode.mjs', import.meta.url).href}`
  const opts = process.env.NODE_OPTIONS ?? ''
  if (!opts.includes(hook)) process.env.NODE_OPTIONS = `${opts} ${hook}`.trim()
}

/** The record: one line per attempt to contact the outside. */
export const outsideLog = () => process.env.SKIRL_TEST_OFFLINE ?? ''

const sinkPort = () => Number(process.env.SKIRL_E2E_SINK_PORT ?? 18499)

/**
 * Chromium's flags for a run that stays on this machine. Loopback goes
 * straight there (Chromium never sends it to a proxy), and so do the names
 * a test maps to 127.0.0.1 (names); everything else goes to the sink,
 * which refuses it. No other name resolves, should anything bypass the
 * proxy.
 *
 * Chromium's own background traffic: Playwright's flags turn off updates,
 * sync, field trials, network time and search preconnects. What was left,
 * the full Chromium's (channel "chromium") autofill queries about every
 * form it sees (content-autofill.googleapis.com), goes to a closed port
 * on this machine: Chromium has no switch to turn them off, and a
 * --disable-features of ours would replace Playwright's list, which brings
 * the network time and www.google.com back (measured with Chromium 159).
 */
export function offlineArgs(names: string[] = []): string[] {
  const rules = [...names.map((n) => `MAP ${n} 127.0.0.1`), 'MAP * ~NOTFOUND', 'EXCLUDE localhost', 'EXCLUDE 127.0.0.1']
  return [
    `--proxy-server=http://127.0.0.1:${sinkPort()}`,
    ...(names.length > 0 ? [`--proxy-bypass-list=${names.join(';')}`] : []),
    `--host-resolver-rules=${rules.join(', ')}`,
    '--autofill-server-url=http://127.0.0.1:9/',
  ]
}

/** Writes an attempt down, with what it was for and never a path or query. */
export function noteOutside(line: string) {
  appendFileSync(outsideLog(), `${new Date().toISOString()} ${line}\n`)
}

/** The sink Chromium's proxy setting points at; its stop function. */
export async function startSink(): Promise<() => Promise<void>> {
  const server = createServer((req, res) => {
    let origin = '(an address that does not parse)'
    try {
      origin = new URL(req.url ?? '').origin
    } catch {
      // kept as said
    }
    noteOutside(`browser (pid ${process.pid}'s sink): refused ${req.method} ${origin}: outside this machine`)
    res.writeHead(403, { Connection: 'close' }).end()
  })
  server.on('connect', (req, socket) => {
    noteOutside(`browser (pid ${process.pid}'s sink): refused CONNECT ${req.url}: outside this machine`)
    socket.end('HTTP/1.1 403 Forbidden\r\nContent-Length: 0\r\nConnection: close\r\n\r\n')
  })
  await new Promise<void>((ok, fail) => {
    server.once('error', fail)
    server.listen(sinkPort(), '127.0.0.1', () => ok())
  })
  return () => new Promise<void>((ok) => server.close(() => ok()))
}

/** What the record holds so far. */
export function outsideAttempts(): string[] {
  try {
    return readFileSync(outsideLog(), 'utf8').split('\n').filter(Boolean)
  } catch {
    return []
  }
}

/**
 * Takes out of the record the lines written since the first from lines
 * that match one of meant, and returns them: offline.spec.ts's own, meant
 * attempts. Every other line stays for the teardown.
 */
export function takeOutside(from: number, meant: RegExp[]): string[] {
  const lines = outsideAttempts()
  const taken = lines.slice(from).filter((l) => meant.some((m) => m.test(l)))
  const kept = [...lines.slice(0, from), ...lines.slice(from).filter((l) => !taken.includes(l))]
  writeFileSync(outsideLog(), kept.map((l) => `${l}\n`).join(''))
  return taken
}
