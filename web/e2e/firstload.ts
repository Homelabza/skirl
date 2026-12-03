// SPDX-License-Identifier: AGPL-3.0-only

// What a first visit costs behind a proxy that does not compress
// (docs/specs/T1a.md, section 1): a fresh Skirl of its own, and a plain
// HTTP proxy in front of it that passes every byte through unchanged and
// counts them, per request: the bytes on the wire (status line, headers
// and body as sent) and the body once decoded.

import { type ChildProcess, spawn } from 'node:child_process'
import { mkdirSync, mkdtempSync, openSync, rmSync } from 'node:fs'
import { createServer, request as httpRequest, type Server } from 'node:http'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { createBrotliDecompress, createGunzip, createInflate, createZstdDecompress } from 'node:zlib'
import type { Transform } from 'node:stream'
import { skirlEnv } from './setupToken.ts'

const SKIRL_PORT = Number(process.env.SKIRL_E2E_FIRSTLOAD_PORT ?? 18530)
const PROXY_PORT = SKIRL_PORT + 1
export const DIRECT = `http://127.0.0.1:${SKIRL_PORT}`
export const ORIGIN = `http://127.0.0.1:${PROXY_PORT}`

/** One request as the proxy saw it. */
export type Seen = { path: string; status: number; encoding: string; wire: number; body: number; open: boolean }

/**
 * A fresh Skirl of its own on 127.0.0.1:port (firstload.spec.ts,
 * live.spec.ts), its log in e2e-results/server-<name>.log; dir is its data
 * directory, for the skirl commands run beside it (streams.spec.ts).
 * Without rate limits (--no-rate-limit, as e2e/serve.mjs says why) unless
 * opts.rateLimits: the burst specs need the real ones (e2e/burst.ts).
 */
export async function startSkirl(port = SKIRL_PORT, name = 'firstload', opts: { rateLimits?: boolean } = {}): Promise<{ stop: () => void; dir: string }> {
  const direct = `http://127.0.0.1:${port}`
  const bin = resolve(process.env.SKIRL_BIN ?? '../skirl-e2e')
  const dir = mkdtempSync(join(tmpdir(), `skirl-e2e-${name}-`))
  mkdirSync('e2e-results', { recursive: true })
  const log = openSync(`e2e-results/server-${name}.log`, 'w')
  const args = ['serve', '--listen', `127.0.0.1:${port}`, '--data-dir', dir, ...(opts.rateLimits ? [] : ['--no-rate-limit'])]
  const child: ChildProcess = spawn(bin, args, {
    stdio: ['ignore', log, log],
    env: skirlEnv(),
  })
  const stop = () => {
    child.kill('SIGTERM')
    rmSync(dir, { recursive: true, force: true })
  }
  for (let i = 0; i < 100; i++) {
    try {
      if ((await fetch(`${direct}/v1/health`)).ok) return { stop, dir }
    } catch {
      /* not up yet */
    }
    await new Promise((r) => setTimeout(r, 100))
  }
  stop()
  throw new Error(`skirl did not start (${bin})`)
}

function decoder(encoding: string): Transform | null {
  switch (encoding) {
    case 'br':
      return createBrotliDecompress()
    case 'gzip':
      return createGunzip()
    case 'deflate':
      return createInflate()
    case 'zstd':
      return createZstdDecompress()
    default:
      return null
  }
}

/** The counting proxy. seen() lists what passed since the last reset(). */
export async function startProxy(): Promise<{ seen: () => Seen[]; reset: () => void; close: () => Promise<void> }> {
  let log: Seen[] = []
  const server: Server = createServer((req, res) => {
    const up = httpRequest(
      { host: '127.0.0.1', port: SKIRL_PORT, method: req.method, path: req.url, headers: req.headers },
      (ur) => {
        const encoding = String(ur.headers['content-encoding'] ?? '')
        const head = `HTTP/1.1 ${ur.statusCode} ${ur.statusMessage}\r\n` +
          ur.rawHeaders.reduce((s, v, i) => s + (i % 2 === 0 ? `${v}: ` : `${v}\r\n`), '') + '\r\n'
        const s: Seen = { path: req.url ?? '/', status: ur.statusCode ?? 0, encoding, wire: Buffer.byteLength(head), body: 0, open: true }
        log.push(s)
        const d = decoder(encoding)
        d?.on('data', (c: Buffer) => (s.body += c.length))
        d?.on('error', () => {})
        res.writeHead(ur.statusCode ?? 502, ur.rawHeaders)
        ur.on('data', (c: Buffer) => {
          s.wire += c.length
          if (d) d.write(c)
          else s.body += c.length
          res.write(c)
        })
        ur.on('end', () => {
          s.open = false
          d?.end()
          res.end()
        })
      },
    )
    up.on('error', () => res.destroy())
    req.pipe(up)
  })
  await new Promise<void>((r) => server.listen(PROXY_PORT, '127.0.0.1', r))
  return {
    seen: () => log.map((s) => ({ ...s })),
    reset: () => {
      log = []
    },
    close: () =>
      new Promise((r) => {
        server.closeAllConnections()
        server.close(() => r())
      }),
  }
}

/** Totals of a visit; a stream still open counts with what arrived. */
export function totals(seen: Seen[]) {
  return {
    requests: seen.length,
    wire: seen.reduce((n, s) => n + s.wire, 0),
    body: seen.reduce((n, s) => n + s.body, 0),
  }
}
