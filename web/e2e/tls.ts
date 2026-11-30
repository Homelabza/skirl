// SPDX-License-Identifier: AGPL-3.0-only

// TLS in front of a Skirl of its own, ending in this process, as
// integrations.spec.ts does it: the bytes go on to Skirl as they are
// (WebSockets too), so Skirl sees plain HTTP from 127.0.0.1. The
// certificate is made for the run, for 127.0.0.1 and localhost (two names
// of one server), and the browser is told to trust it by its key
// (spkiHash, as proxies.ts), so service workers run on it too.

import { execFileSync } from 'node:child_process'
import { mkdtempSync, readFileSync, rmSync } from 'node:fs'
import { connect, type Server } from 'node:net'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { createServer as createTLSServer } from 'node:tls'

export type Cert = { dir: string; key: Buffer; cert: Buffer; spki: string; remove: () => void }

/** A self-signed certificate for 127.0.0.1 and localhost, in a directory of its own. */
export function makeCert(): Cert {
  const dir = mkdtempSync(join(tmpdir(), 'skirl-e2e-tls-'))
  execFileSync('openssl', [
    'req', '-x509', '-newkey', 'ec', '-pkeyopt', 'ec_paramgen_curve:P-256', '-nodes', '-days', '2',
    '-keyout', join(dir, 'key.pem'), '-out', join(dir, 'cert.pem'),
    '-subj', '/CN=localhost', '-addext', 'subjectAltName=DNS:localhost,IP:127.0.0.1',
  ], { stdio: 'ignore' })
  const pub = execFileSync('openssl', ['x509', '-pubkey', '-noout', '-in', join(dir, 'cert.pem')])
  const der = execFileSync('openssl', ['pkey', '-pubin', '-outform', 'der'], { input: pub })
  const spki = execFileSync('openssl', ['dgst', '-sha256', '-binary'], { input: der }).toString('base64')
  return {
    dir,
    key: readFileSync(join(dir, 'key.pem')),
    cert: readFileSync(join(dir, 'cert.pem')),
    spki,
    remove: () => rmSync(dir, { recursive: true, force: true }),
  }
}

/** TLS on 127.0.0.1:port, passed on to 127.0.0.1:upstream. */
export async function tlsFront(port: number, upstream: number, c: Cert): Promise<{ close: () => Promise<void> }> {
  const open = new Set<{ destroy: () => void }>()
  const server: Server = createTLSServer({ key: c.key, cert: c.cert }, (client) => {
    const up = connect(upstream, '127.0.0.1')
    const end = () => {
      client.destroy()
      up.destroy()
      open.delete(client)
    }
    open.add(client)
    client.on('error', end).on('close', end)
    up.on('error', end).on('close', end)
    client.pipe(up).pipe(client)
  })
  await new Promise<void>((ok) => server.listen(port, '127.0.0.1', ok))
  return {
    close: () =>
      new Promise<void>((ok) => {
        for (const s of open) s.destroy()
        server.close(() => ok())
      }),
  }
}
