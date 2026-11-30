// SPDX-License-Identifier: AGPL-3.0-only

// Real reverse proxies in Docker for proxies.spec.ts: a test certificate,
// a fresh Skirl on this machine, and one proxy container at a time on
// https://notify.test:18443 (the browser maps notify.test to 127.0.0.1).

import { type ChildProcess, execFileSync, spawn, spawnSync } from 'node:child_process'
import { mkdirSync, mkdtempSync, openSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { CONTAINER_HOST, NO_DNS } from './hostaddr.ts'
import { image } from './images.ts'
import { skirlEnv } from './setupToken.ts'

export const HOST = 'notify.test'
export const PROXY_PORT = Number(process.env.SKIRL_E2E_PROXY_PORT ?? 18443)
export const ORIGIN = `https://${HOST}:${PROXY_PORT}`
/** Where a proxy's port 80, plain HTTP, is published when a test asks for it (http: true). */
export const PROXY_HTTP_PORT = Number(process.env.SKIRL_E2E_PROXY_HTTP_PORT ?? 18444)
const SKIRL_PORT = Number(process.env.SKIRL_E2E_PROXIED_PORT ?? 18520)
/** Where the proxies reach Skirl. */
export const UPSTREAM = `host.docker.internal:${SKIRL_PORT}`
/** Skirl directly, for setting up and resetting: where it listens (hostaddr.ts). */
export const DIRECT = `http://${CONTAINER_HOST}:${SKIRL_PORT}`

// Exact images, by tag and digest (images.Dockerfile), so a new release or
// a moved tag cannot change what the tests prove.
export const IMAGES = {
  nginx: image('nginx'),
  caddy: image('caddy'),
  traefik: image('traefik'),
}

// SKIRL_E2E_ID (CI: the run's id) keeps two runs' names apart on one machine;
// every name starts with skirl, which scripts/ci/cleanup.sh removes.
export const E2E_ID = process.env.SKIRL_E2E_ID ?? ''
const CONTAINER = `skirl-e2e-proxy${E2E_ID}`
const NETWORK = `skirl-e2e-proxies${E2E_ID}`

export function dockerAvailable(): boolean {
  return spawnSync('docker', ['info'], { stdio: 'ignore', timeout: 15_000 }).status === 0
}

/** Pulls the images not here yet. */
export function pullImages() {
  for (const image of Object.values(IMAGES)) {
    if (spawnSync('docker', ['image', 'inspect', image], { stdio: 'ignore' }).status !== 0) {
      execFileSync('docker', ['pull', '-q', image], { stdio: 'ignore', timeout: 180_000 })
    }
  }
}

/**
 * The base64 SHA-256 of the certificate's public key, for Chromium's
 * --ignore-certificate-errors-spki-list: the browser then trusts it as a
 * valid certificate (service workers included, which a merely ignored
 * certificate error does not allow).
 */
export function spkiHash(dir: string): string {
  const pub = execFileSync('openssl', ['x509', '-pubkey', '-noout', '-in', join(dir, 'cert.pem')])
  const der = execFileSync('openssl', ['pkey', '-pubin', '-outform', 'der'], { input: pub })
  return execFileSync('openssl', ['dgst', '-sha256', '-binary'], { input: der }).toString('base64')
}

/** A self-signed certificate for notify.test, in its own directory. */
export function makeCerts(): string {
  const dir = mkdtempSync(join(tmpdir(), 'skirl-e2e-certs-'))
  execFileSync('openssl', [
    'req', '-x509', '-newkey', 'ec', '-pkeyopt', 'ec_paramgen_curve:P-256', '-nodes', '-days', '2',
    '-keyout', join(dir, 'key.pem'), '-out', join(dir, 'cert.pem'),
    '-subj', `/CN=${HOST}`, '-addext', `subjectAltName=DNS:${HOST}`,
  ], { stdio: 'ignore' })
  return dir
}

/**
 * Starts the e2e binary with a fresh data dir. Containers reach it as
 * host.docker.internal: it listens on CONTAINER_HOST (hostaddr.ts), the
 * Docker bridge's gateway on Linux, never the machine's own network.
 */
export async function startSkirl(): Promise<{ stop: () => void }> {
  const bin = resolve(process.env.SKIRL_BIN ?? '../skirl-e2e')
  const dir = mkdtempSync(join(tmpdir(), 'skirl-e2e-proxied-'))
  mkdirSync('e2e-results', { recursive: true })
  const log = openSync('e2e-results/server-proxied.log', 'w')
  const listen = `${CONTAINER_HOST}:${SKIRL_PORT}`
  const child: ChildProcess = spawn(bin, ['serve', '--listen', listen, '--data-dir', dir], { stdio: ['ignore', log, log], env: skirlEnv() })
  const stop = () => {
    child.kill('SIGTERM')
    rmSync(dir, { recursive: true, force: true })
  }
  for (let i = 0; i < 100; i++) {
    try {
      if ((await fetch(`${DIRECT}/v1/health`)).ok) return { stop }
    } catch {
      /* not up yet */
    }
    await new Promise((r) => setTimeout(r, 100))
  }
  stop()
  throw new Error(`${bin} did not start (see e2e-results/server-proxied.log)`)
}

export type Proxy = { name: string; stop: () => void }

function docker(args: string[]) {
  return execFileSync('docker', args, { encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] })
}

let saved = 0

/** Removes the proxy containers, keeping their logs in e2e-results/proxies/. */
export function removeProxies() {
  mkdirSync('e2e-results/proxies', { recursive: true })
  for (const name of [CONTAINER, `${CONTAINER}-back`]) {
    const logs = spawnSync('docker', ['logs', name], { encoding: 'utf8' })
    if (logs.status === 0) writeFileSync(`e2e-results/proxies/${String(++saved).padStart(2, '0')}-${name}.log`, logs.stdout + logs.stderr)
    spawnSync('docker', ['rm', '-f', '-v', name], { stdio: 'ignore' })
  }
  spawnSync('docker', ['network', 'rm', NETWORK], { stdio: 'ignore' })
}

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms))

/**
 * On Linux, Docker gives each new container an interface on this machine,
 * whose IPv6 address finishes its setup (duplicate address detection)
 * about a second later. Chromium closes every HTTP/2 connection when this
 * machine's addresses change (ERR_NETWORK_CHANGED in its network log), so
 * a test stream through Caddy or Traefik would be cut. Wait until no
 * address is still tentative. Docker Desktop's containers live in a VM
 * and change nothing here.
 */
async function networkSettled() {
  if (process.platform !== 'linux') return
  for (let i = 0; i < 50; i++) {
    const r = spawnSync('ip', ['-o', '-6', 'addr', 'show', 'tentative'], { encoding: 'utf8' })
    if (r.status !== 0) break
    if (r.stdout.trim() === '') return sleep(500)
    await sleep(200)
  }
  await sleep(3000)
}

/** Waits until the proxy answers HTTPS for notify.test. */
async function ready(): Promise<void> {
  for (let i = 0; i < 100; i++) {
    const r = spawnSync('curl', ['-sk', '-o', '/dev/null', '-w', '%{http_code}', '--resolve', `${HOST}:${PROXY_PORT}:127.0.0.1`, `${ORIGIN}/v1/health`], {
      encoding: 'utf8',
      timeout: 5000,
    })
    if (r.stdout === '200') return
    await new Promise((res) => setTimeout(res, 200))
  }
  throw new Error(`the proxy did not answer: ${docker(['logs', '--tail', '30', CONTAINER])}`)
}

type Run = { image: string; files: Record<string, string>; mount: string; certs: string; args?: string[]; name?: string; publish?: boolean; network?: boolean; ready?: boolean; http?: boolean }

/**
 * Runs one proxy container with the given files mounted read-only, the
 * test certificate at /certs, and port 443 published on 127.0.0.1 (and
 * port 80 on PROXY_HTTP_PORT with http: true). With
 * ready: false it does not wait for Skirl's health through the proxy (a
 * proxy whose upstream is down on purpose).
 */
export async function runProxy(r: Run): Promise<Proxy> {
  const name = r.name ?? CONTAINER
  const dir = mkdtempSync(join(tmpdir(), 'skirl-e2e-proxy-'))
  for (const [file, text] of Object.entries(r.files)) writeFileSync(join(dir, file), text)
  const args = ['run', '-d', '--name', name, '--add-host', 'host.docker.internal:host-gateway', ...NO_DNS, '-v', `${dir}:${r.mount}:ro`, '-v', `${r.certs}:/certs:ro`]
  if (r.publish !== false) args.push('-p', `127.0.0.1:${PROXY_PORT}:443`)
  if (r.http) args.push('-p', `127.0.0.1:${PROXY_HTTP_PORT}:80`)
  if (r.network) args.push('--network', NETWORK)
  docker([...args, r.image, ...(r.args ?? [])])
  if (r.publish !== false && r.ready !== false) await ready()
  await networkSettled()
  return {
    name,
    stop: () => {
      mkdirSync('e2e-results/proxies', { recursive: true })
      const logs = spawnSync('docker', ['logs', name], { encoding: 'utf8' })
      if (logs.status === 0) writeFileSync(`e2e-results/proxies/${String(++saved).padStart(2, '0')}-${name}.log`, logs.stdout + logs.stderr)
      spawnSync('docker', ['rm', '-f', '-v', name], { stdio: 'ignore' })
      rmSync(dir, { recursive: true, force: true })
    },
  }
}

/** A network for two proxies in a row; returns its subnet. */
export function makeNetwork(): string {
  docker(['network', 'create', NETWORK])
  return docker(['network', 'inspect', NETWORK, '--format', '{{(index .IPAM.Config 0).Subnet}}']).trim()
}

/** nginx with TLS for notify.test and these lines in location /. */
export function nginxConf(lines: string[], upstream = UPSTREAM): string {
  return [
    'server {',
    '    listen 443 ssl;',
    `    server_name ${HOST};`,
    '    ssl_certificate /certs/cert.pem;',
    '    ssl_certificate_key /certs/key.pem;',
    '    location / {',
    `        proxy_pass http://${upstream};`,
    ...lines.map((l) => `        ${l}`),
    '    }',
    '}',
    '',
  ].join('\n')
}

/** Traefik's dynamic configuration lines for the test certificate (mounted at /certs). */
export const traefikCert = ['tls:', '  certificates:', '    - certFile: /certs/cert.pem', '      keyFile: /certs/key.pem', ''].join('\n')

export function nginx(certs: string, conf: string) {
  return runProxy({ image: IMAGES.nginx, files: { 'default.conf': conf }, mount: '/etc/nginx/conf.d', certs })
}
