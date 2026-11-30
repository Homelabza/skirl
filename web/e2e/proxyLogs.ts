// SPDX-License-Identifier: AGPL-3.0-only

// RC1 1.1, for proxies.spec.ts: requests that fail on purpose behind a real
// proxy, each carrying secrets where Skirl's senders and its app carry them
// (a receipt token or a file's id in the path, ?auth= in the query, a token
// in a header), and every log the proxy wrote: what its container printed
// and every file anywhere in it.

import { execFile, spawnSync } from 'node:child_process'
import { randomBytes } from 'node:crypto'
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { createServer, type Socket, connect as tcpConnect } from 'node:net'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { connect as tlsConnect } from 'node:tls'
import { nginxRedirect, nginxServer } from '../src/setup/deployExamples.ts'
import { CADDY_LOG_LINES, caddyFull, SKIRL_ADDRESS, traefikFull } from '../src/setup/fixes.ts'
import { expect, test } from './helpers.ts'
import { CONTAINER_HOST } from './hostaddr.ts'
import { HOST, IMAGES, ORIGIN, PROXY_HTTP_PORT, PROXY_PORT, type Proxy, runProxy, traefikCert, UPSTREAM } from './proxies.ts'

/** Where the upstream that fails on purpose listens (brokenUpstream). */
export const BROKEN_PORT = Number(process.env.SKIRL_E2E_PROXY_BROKEN_PORT ?? 18446)
/** It, as the proxies reach it. */
export const BROKEN_UPSTREAM = `host.docker.internal:${BROKEN_PORT}`
/** Nothing listens there, inside the proxy's container: Skirl stopped. */
export const DOWN = '127.0.0.1:1'

/** The secrets one run sends; none may reach a log. */
export type Secrets = { receipt: string; file: string; query: string; header: string }

/** A file's id keeps its first 6 characters in a log, as in Skirl's own (attach.LogID): these, which are no secret. */
export const FILE_KEPT = 'abcdef'

export function newSecrets(): Secrets {
  const s = () => randomBytes(12).toString('hex')
  return { receipt: s(), file: s(), query: s(), header: s() }
}

export const secretList = (s: Secrets): string[] => [s.receipt, s.file, s.query, s.header]

/** The secrets found in text, by name. */
export function found(text: string, s: Secrets): (keyof Secrets)[] {
  return (Object.keys(s) as (keyof Secrets)[]).filter((k) => text.includes(s[k]))
}

/** Each line of text that holds a secret, the secrets replaced by <secret>. */
export function leakedLines(text: string, s: Secrets): string[] {
  const all = secretList(s)
  return text
    .split('\n')
    .filter((l) => all.some((x) => l.includes(x)))
    .map((l) => all.reduce((acc, x) => acc.replaceAll(x, '<secret>'), l).slice(0, 700))
}

/** Every route whose address carries a secret (internal/api/logpath.go), and ?auth= on ntfy's. */
export function addresses(s: Secrets): [string, string][] {
  const file = FILE_KEPT + s.file
  return [
    ['POST', `/api/v1/receipts/${s.receipt}?auth=${s.query}`],
    ['POST', `/api/v1/receipts/${s.receipt}/key`],
    ['POST', `/api/v1/receipts/${s.receipt}/move`],
    ['POST', `/api/v1/receipts/${s.receipt}/failure?auth=${s.query}`],
    ['GET', `/file/${file}.png?auth=${s.query}`],
    ['GET', `/api/v1/files/${file}`],
    ['POST', `/alerts?auth=${s.query}`],
    ['GET', `/v1/health?x=1&auth=${s.query}`],
    ['POST', `/alerts?template=slack&auth=${s.query}`],
    ['GET', `/alerts/json?poll=1&auth=${s.query}`],
  ]
}

/** The headers every request carries: credentials Caddy does not hide (X-Setup-Token, ntfy's X-Token) and those it does. */
const headers = (s: Secrets) => [
  '-H',
  `X-Setup-Token: ${s.header}`,
  '-H',
  `X-Token: ${s.header}`,
  '-H',
  `Authorization: Bearer ${s.header}`,
  '-H',
  `Cookie: skirl_session=${s.header}`,
  '-H',
  `Referer: ${ORIGIN}/file/${FILE_KEPT}${s.file}`,
]

/**
 * One request through the proxy with curl, trusting the test certificate
 * (certs: its directory): its status, 000 for none. Not spawnSync: the
 * broken upstream answers from this process.
 */
export function send(method: string, path: string, s: Secrets, opts: { certs: string; plainPort?: boolean; maxTime?: number; bodyFile?: string }): Promise<string> {
  const base = opts.plainPort ? `http://${HOST}:${PROXY_HTTP_PORT}` : ORIGIN
  const port = opts.plainPort ? PROXY_HTTP_PORT : PROXY_PORT
  const maxTime = opts.maxTime ?? 10
  const args = ['-s', '--cacert', join(opts.certs, 'cert.pem'), '-o', '/dev/null', '-w', '%{http_code}', '-X', method, '--max-time', String(maxTime), '--resolve', `${HOST}:${port}:127.0.0.1`, ...headers(s)]
  if (opts.bodyFile) args.push('--data-binary', `@${opts.bodyFile}`)
  else if (method === 'POST' || method === 'PUT') args.push('-d', 'hi')
  return new Promise((resolve) => {
    // curl's exit code (18 for an answer cut short, 28 for none in time) does not matter: the status does.
    execFile('curl', [...args, `${base}${path}`], { encoding: 'utf8', timeout: (maxTime + 5) * 1000 }, (_, stdout) => resolve(stdout ?? ''))
  })
}

/** A request no proxy should pass on, or a connection that breaks the rules. */
type Bad = { what: string; bytes: string; plain?: boolean; end?: boolean }

export function badRequests(s: Secrets): Bad[] {
  const file = FILE_KEPT + s.file
  const h = `Host: ${HOST}\r\nX-Setup-Token: ${s.header}\r\nConnection: close\r\n`
  return [
    { what: 'an invalid header line', bytes: `GET /api/v1/receipts/${s.receipt}?auth=${s.query} HTTP/1.1\r\n${h}Bad Header\r\n\r\n` },
    // Over nginx's 8 KB and Go's 1 MB (Caddy's and Traefik's servers).
    { what: 'headers too large', bytes: `GET /file/${file}?auth=${s.query} HTTP/1.1\r\n${h}X-Big: ${'a'.repeat(1_100_000)}\r\n\r\n` },
    { what: 'a bad escape in the path', bytes: `GET /api/v1/receipts/${s.receipt}/%zz?auth=${s.query} HTTP/1.1\r\n${h}\r\n` },
    { what: 'an unknown HTTP version', bytes: `GET /api/v1/files/${file}?auth=${s.query} HTTP/9.9\r\n${h}\r\n` },
    { what: 'Content-Length and chunked at once', bytes: `POST /api/v1/receipts/${s.receipt}/failure?auth=${s.query} HTTP/1.1\r\n${h}Content-Length: 4\r\nTransfer-Encoding: chunked\r\n\r\n0\r\n\r\n` },
    { what: 'a body its client cuts off', bytes: `POST /api/v1/receipts/${s.receipt}/key?auth=${s.query} HTTP/1.1\r\n${h}Content-Length: 1000\r\n\r\nshort`, end: true },
    // Valid, but not the path alone: what the filters must still find.
    { what: 'a whole address as the target', bytes: `POST https://${HOST}/api/v1/receipts/${s.receipt}/move?auth=${s.query} HTTP/1.1\r\n${h}Content-Length: 2\r\n\r\nhi` },
    { what: 'doubled slashes', bytes: `GET //file//${file}?auth=${s.query} HTTP/1.1\r\n${h}\r\n` },
    { what: 'plain HTTP to the HTTPS port (a TLS error)', bytes: `GET /api/v1/receipts/${s.receipt}?auth=${s.query} HTTP/1.1\r\n${h}\r\n`, plain: true },
  ]
}

/**
 * Sends a bad request's bytes as they are to the proxy's HTTPS port, over
 * TLS that trusts the test certificate (certs: its directory), or plain;
 * its first line of answer, or "" for none.
 */
export function sendRaw(bad: Bad, certs: string): Promise<string> {
  return new Promise((resolve) => {
    let got = ''
    const sock = bad.plain
      ? tcpConnect({ host: '127.0.0.1', port: PROXY_PORT })
      : tlsConnect({ host: '127.0.0.1', port: PROXY_PORT, servername: HOST, ca: readFileSync(join(certs, 'cert.pem')), ALPNProtocols: ['http/1.1'] })
    const done = () => {
      sock.destroy()
      resolve(got.split('\r\n')[0] ?? '')
    }
    sock.setTimeout(3000, done)
    sock.once(bad.plain ? 'connect' : 'secureConnect', () => (bad.end ? sock.end(bad.bytes) : sock.write(bad.bytes)))
    sock.on('data', (d: Buffer) => {
      got += d.toString('latin1')
    })
    sock.on('error', done)
    sock.on('close', done)
  })
}

/**
 * An upstream that fails on purpose: once a request's head has arrived, it
 * resets the connection (reset), answers the start of an event stream and
 * then drops it (cut, as Skirl stopping mid-stream), or never answers
 * (hang, until the client gives up).
 */
export type Broken = { mode: 'reset' | 'cut' | 'hang'; close: () => Promise<void> }

export async function brokenUpstream(): Promise<Broken> {
  const sockets = new Set<Socket>()
  const state: Broken = { mode: 'reset', close: async () => {} }
  const server = createServer((sock) => {
    sockets.add(sock)
    sock.on('close', () => sockets.delete(sock))
    sock.on('error', () => {})
    let head = ''
    sock.on('data', (d: Buffer) => {
      if (head.includes('\r\n\r\n')) return
      head += d.toString('latin1')
      if (!head.includes('\r\n\r\n')) return
      if (state.mode === 'reset') sock.resetAndDestroy()
      else if (state.mode === 'cut') {
        sock.write('HTTP/1.1 200 OK\r\nContent-Type: text/event-stream\r\nCache-Control: no-store\r\nTransfer-Encoding: chunked\r\n\r\n6\r\nhello\n\r\n')
        setTimeout(() => sock.destroy(), 500)
      }
    })
  })
  await new Promise<void>((ok, fail) => {
    server.once('error', fail)
    server.listen(BROKEN_PORT, CONTAINER_HOST, ok)
  })
  state.close = () =>
    new Promise<void>((ok) => {
      for (const sock of sockets) sock.destroy()
      server.close(() => ok())
    })
  return state
}

/** A file every search must find: proof that it reads the container's files. */
const PLANTED = '/tmp/skirl-e2e-planted.log'

/**
 * Every log a proxy container wrote: what it printed (docker logs), and the
 * files anywhere in it (its layer and its volumes; not /proc, /sys, /dev)
 * that hold one of these secrets. One file is planted with the first
 * secret first, so a search that reads nothing fails.
 */
export function everyLog(container: string, secrets: string[]): { printed: string; files: string[] } {
  const planted = randomBytes(12).toString('hex')
  spawnSync('docker', ['exec', container, 'sh', '-c', `echo ${planted} > ${PLANTED}`])
  const printed = spawnSync('docker', ['logs', container], { encoding: 'utf8', maxBuffer: 64 << 20 })
  const search = spawnSync(
    'docker',
    ['exec', container, 'find', '/', '(', '-path', '/proc', '-o', '-path', '/sys', '-o', '-path', '/dev', ')', '-prune', '-o', '-type', 'f', '-exec', 'grep', '-lF', '-e', planted, ...secrets.flatMap((x) => ['-e', x]), '{}', '+'],
    { encoding: 'utf8', timeout: 60_000 },
  )
  const files = search.stdout.split('\n').filter(Boolean)
  if (!files.includes(PLANTED)) throw new Error(`the search of ${container}'s files found nothing, not even ${PLANTED}: ${search.stderr}`)
  return { printed: `${printed.stdout}${printed.stderr}`, files: files.filter((f) => f !== PLANTED) }
}

// --- The proxies as shipped, and the runs -------------------------------------

/** What every run needs: the test certificate's directory, a file to upload, the broken upstream. */
export type Lab = { certs: string; bodyFile: string; broken: Broken; close: () => Promise<void> }

export async function openLab(certs: string): Promise<Lab> {
  const dir = mkdtempSync(join(tmpdir(), 'skirl-e2e-body-'))
  const bodyFile = join(dir, 'file.bin')
  writeFileSync(bodyFile, randomBytes(100_000)) // over nginx's 16 KB in memory: it goes to a temporary file
  const broken = await brokenUpstream()
  return {
    certs,
    bodyFile,
    broken,
    close: async () => {
      await broken.close()
      rmSync(dir, { recursive: true, force: true })
    },
  }
}

export type Run = Parameters<typeof runProxy>[0]
export type Upstream = 'skirl' | 'down' | 'broken'
export const upstreamOf: Record<Upstream, string> = { skirl: UPSTREAM, down: DOWN, broken: BROKEN_UPSTREAM }

/** nginx as deploy/nginx/skirl.conf has it (or conf), its own main error log at info. */
export const nginxRun = (certs: string, upstream: string, conf = `${nginxRedirect(HOST)}\n${nginxServer(HOST, upstream, '/certs/cert.pem', '/certs/key.pem')}`): Run => ({
  image: IMAGES.nginx,
  files: { 'default.conf': conf },
  mount: '/etc/nginx/conf.d',
  certs,
  args: ['nginx', '-g', 'daemon off; error_log stderr info;'],
})

/** Caddy with the shipped Caddyfile (or other global options), the test certificate for Let's Encrypt's. */
export const caddyRun = (certs: string, upstream: string, globals = CADDY_LOG_LINES.join('\n')): Run => ({
  image: IMAGES.caddy,
  files: {
    Caddyfile: caddyFull(HOST)
      .text.replace(CADDY_LOG_LINES.join('\n'), globals)
      .replace(SKIRL_ADDRESS, upstream)
      .replace(`${HOST} {\n`, `${HOST} {\n\ttls /certs/cert.pem /certs/key.pem\n`),
  },
  mount: '/etc/caddy',
  certs,
})

/** Traefik with Skirl's router, and a static configuration of its entry points and the file provider (and more): its log at its default level. */
export const traefikRun = (certs: string, upstream: string, more = ''): Run => ({
  image: IMAGES.traefik,
  files: {
    'traefik.yml': ['entryPoints:', '  web:', '    address: ":80"', '  websecure:', '    address: ":443"', 'providers:', '  file:', '    filename: /etc/traefik/dynamic.yml', more].join('\n'),
    'dynamic.yml': `${traefikFull(HOST).text.replace(SKIRL_ADDRESS, upstream)}\n${traefikCert}`,
  },
  mount: '/etc/traefik',
  certs,
})

/**
 * Starts a proxy in front of upstream, sends there everything that fails,
 * and returns what it answered and every log it wrote. extra runs last,
 * before the logs are read.
 */
export async function failEverything(lab: Lab, run: Run, upstream: Upstream, s: Secrets, extra?: (proxy: Proxy) => Promise<void>) {
  const { certs, broken } = lab
  const proxy = await runProxy({ ...run, ready: upstream === 'skirl', http: true })
  try {
    // Up once it answers as its upstream makes it: 502 for none, 200 for a stream cut short.
    broken.mode = 'cut'
    const up = upstream === 'down' ? '502' : '200'
    for (let i = 0; upstream !== 'skirl' && i < 100 && (await send('GET', '/v1/health', s, { certs })) !== up; i++) await new Promise((r) => setTimeout(r, 200))
    const answers: Record<string, string> = {}
    if (upstream === 'broken') {
      // Resets last: nginx counts them against the upstream's addresses
      // (host.docker.internal may have two) and then answers 502 at once
      // for a while, whatever the upstream would do.
      for (const mode of ['cut', 'hang', 'reset'] as const) {
        broken.mode = mode
        // A stream and a file are what a stop mid-answer or a hang cuts short.
        const list = mode === 'reset' ? addresses(s) : addresses(s).filter(([, p]) => p.startsWith('/alerts/json') || p.startsWith('/api/v1/files/'))
        for (const [m, p] of list) answers[`${mode} ${m} ${p}`] = await send(m, p, s, { certs, maxTime: mode === 'hang' ? 2 : 10 })
      }
      broken.mode = 'reset'
    } else {
      for (const [m, p] of addresses(s)) answers[`${m} ${p}`] = await send(m, p, s, { certs })
      answers['PUT a file /alerts?auth='] = await send('PUT', `/alerts?auth=${s.query}`, s, { certs, bodyFile: lab.bodyFile })
      for (const [m, p] of addresses(s).slice(0, 4)) answers[`port 80 ${m} ${p}`] = await send(m, p, s, { certs, plainPort: true })
      for (const bad of badRequests(s)) answers[bad.what] = await sendRaw(bad, certs)
    }
    await extra?.(proxy)
    await new Promise((r) => setTimeout(r, 1000)) // what the proxy writes after answering
    return { answers, ...everyLog(proxy.name, secretList(s)) }
  } finally {
    proxy.stop()
  }
}

/** For nginx: its temporary files unwritable, as on a full disk; then a file it must buffer (logged at crit). */
export const diskFull = (lab: Lab, s: Secrets, answers: Record<string, string>) => async (proxy: Proxy) => {
  spawnSync('docker', ['exec', proxy.name, 'chmod', '000', '/var/cache/nginx/client_temp'])
  answers.diskFull = await send('PUT', `/api/v1/receipts/${s.receipt}?auth=${s.query}`, s, { certs: lab.certs, bodyFile: lab.bodyFile })
}

/**
 * The requests failed as meant: with Skirl answering, never the proxy's own
 * 502 or no answer; with it down, 502; broken, as it broke. What each got
 * goes in the report, the secrets replaced.
 */
export function expectFailedAsMeant(name: string, upstream: Upstream, answers: Record<string, string>, s: Secrets) {
  const shown = Object.entries(answers).map(([k, v]) => `${secretList(s).reduce((acc, x) => acc.replaceAll(x, '<secret>'), k)} → ${v}`)
  test.info().annotations.push({ type: `${name}, ${upstream}`, description: shown.join('; ') })
  for (const [k, v] of Object.entries(answers).filter(([key]) => /^(reset |cut |hang )?(GET|POST) \//.test(key))) {
    const want = upstream === 'skirl' ? !['502', '000'].includes(v) : upstream === 'down' ? v === '502' : k.startsWith('reset') ? v === '502' : k.startsWith('cut') ? v === '200' : v === '000'
    expect(want, `${name}, ${upstream}: ${shown.join('\n')}`).toBe(true)
  }
}
