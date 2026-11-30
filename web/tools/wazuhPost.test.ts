// SPDX-License-Identifier: AGPL-3.0-only

// COMP2 and COMP3 (docs/security/review-2026-11.md): how the Wazuh
// integration posts. wazuh-integratord waits for the script with no limit
// of its own and runs one alert at a time (src/os_integrator/integrator.c,
// Wazuh 4.12: waitpid, no timeout), so a server that answers a byte at a
// time held up every alert after it: a socket's timeout is per read. And
// urllib followed redirects, turning the POST into a GET with the token on
// it, and called that a success. Here the script (as the app shows it to
// paste) runs with this machine's python3 against servers these tests
// start: one that drips its answer, one that redirects, and a plain-http one
// on an address of this machine that is not the loopback.

import { spawn } from 'node:child_process'
import { chmodSync, mkdirSync, mkdtempSync, readFileSync, realpathSync, rmSync, writeFileSync } from 'node:fs'
import { createServer as createHTTP, type IncomingMessage, type Server } from 'node:http'
import { type AddressInfo, createServer as createTCP, type Socket } from 'node:net'
import { networkInterfaces, tmpdir } from 'node:os'
import { rootCertificates } from 'node:tls'
import { join } from 'node:path'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it } from 'vitest'
import { currentRevision, type SenderUpgrades, upgradesOf } from '../src/topic/upgrades.ts'
import { WAZUH_SCRIPT } from '../src/topic/wazuhScript.ts'
import { WAZUH_REVISION, wazuhPlainWarning } from '../src/topic/webhookSnippets.ts'

const TOKEN = 'tk_abcdefghijklmnopqrstuvwxyz012'
const CONF = '<ossec_config>\n  <global>\n    <jsonout_output>yes</jsonout_output>\n  </global>\n</ossec_config>\n'
// Builder S's block of ports (SEC3).
const DRIP = 21301
const REDIRECT = 21302
const TARGET = 21303
const PLAIN = 21304

let dir = ''
let home = ''
let alert = ''

beforeEach(() => {
  dir = realpathSync(mkdtempSync(join(tmpdir(), 'skirl-wazuh-post-')))
  home = join(dir, 'ossec')
  for (const d of ['integrations', 'etc', 'logs']) mkdirSync(join(home, d), { recursive: true })
  chmodSync(home, 0o750)
  chmodSync(join(home, 'etc'), 0o770)
  writeFileSync(join(home, 'integrations', 'custom-skirl.py'), WAZUH_SCRIPT)
  writeFileSync(join(home, 'etc', 'ossec.conf'), CONF, { mode: 0o660 })
  chmodSync(join(home, 'etc', 'ossec.conf'), 0o660)
  alert = join(dir, 'alert.json')
  writeFileSync(alert, '{"id":"1764.1","rule":{"id":"5902","level":8}}')
})

afterEach(() => rmSync(dir, { recursive: true, force: true }))

type Run = { status: number | null; stdout: string; stderr: string; ms: number }

/** The script, without blocking this process: the servers below answer from it. */
function run(args: string[], input = '', env: Record<string, string> = {}): Promise<Run> {
  return new Promise((ok) => {
    const start = Date.now()
    const p = spawn('python3', ['-I', join(home, 'integrations', 'custom-skirl.py'), ...args], { env: { ...process.env, ...env } })
    let stdout = ''
    let stderr = ''
    p.stdout.on('data', (b: Buffer) => (stdout += b.toString()))
    p.stderr.on('data', (b: Buffer) => (stderr += b.toString()))
    const kill = setTimeout(() => p.kill('SIGKILL'), 90_000)
    p.on('close', (status) => {
      clearTimeout(kill)
      ok({ status, stdout, stderr, ms: Date.now() - start })
    })
    p.stdin.end(input)
  })
}

/** As wazuh-integratord runs it: alert file, api_key, hook_url, debug, options, timeout, retries. */
const deliver = (hook: string, env: Record<string, string> = {}) => run([alert, TOKEN, hook, '', '', '4', '3'], '', env)
const logOf = () => readFileSync(join(home, 'logs', 'integrations.log'), 'utf8')
const block = (hook: string) =>
  `<integration>\n  <name>custom-skirl</name>\n  <hook_url>${hook}</hook_url>\n  <api_key>${TOKEN}</api_key>\n  <level>7</level>\n  <alert_format>json</alert_format>\n</integration>\n`
const configure = (hook: string) => run(['--configure'], block(hook))

const listen = (s: Server | ReturnType<typeof createTCP>, port: number, host = '127.0.0.1') =>
  new Promise<void>((ok, fail) => {
    s.once('error', fail)
    s.listen(port, host, () => ok())
  })
const close = (s: { close(cb: () => void): unknown } | null) => new Promise<void>((ok) => (s ? s.close(() => ok()) : ok()))

/** The end of a request's headers and its body, by Content-Length. */
function whole(buf: string): boolean {
  const end = buf.indexOf('\r\n\r\n')
  if (end < 0) return false
  const len = Number(/content-length:\s*(\d+)/i.exec(buf.slice(0, end))?.[1] ?? 0)
  return buf.length >= end + 4 + len
}

describe('SEC1 COMP2: the whole post ends within its stated time', () => {
  // Answers a byte every 300 ms for a minute: no read waits long enough for
  // a socket's timeout, so only a deadline for the whole post ends it.
  let server: ReturnType<typeof createTCP> | null = null
  const dripping = new Set<Socket>()
  let mode: 'status' | 'body' = 'status'
  let closedEarly = 0

  beforeAll(async () => {
    server = createTCP((sock) => {
      let got = ''
      let timer: NodeJS.Timeout | undefined
      sock.on('data', (b) => {
        got += b.toString('latin1')
        if (timer || !whole(got)) return
        dripping.add(sock)
        // About 200 bytes either way: a minute at a byte every 300 ms.
        const answer =
          mode === 'status'
            ? `HTTP/1.1 200 OK\r\nX-Slowly: ${'x'.repeat(160)}\r\nContent-Length: 2\r\n\r\n{}`
            : `HTTP/1.1 200 OK\r\nContent-Length: 200\r\n\r\n${'x'.repeat(200)}`
        let i = 0
        // The status line slowly, or the headers at once and the body slowly.
        if (mode === 'body') {
          const head = answer.indexOf('\r\n\r\n') + 4
          sock.write(answer.slice(0, head))
          i = head
        }
        const started = Date.now()
        timer = setInterval(() => {
          if (Date.now() - started > 60_000 || i >= answer.length) return clearInterval(timer)
          sock.write(answer[i++])
        }, 300)
      })
      sock.on('close', () => {
        if (timer) clearInterval(timer)
        if (dripping.delete(sock)) closedEarly++
      })
      sock.on('error', () => undefined)
    })
    await listen(server, DRIP)
  })

  afterAll(async () => {
    for (const s of dripping) s.destroy()
    await close(server)
  })

  for (const m of ['status', 'body'] as const) {
    it(`gives up at its deadline while the server drips the ${m === 'status' ? 'status line' : 'body'}`, async () => {
      mode = m
      const before = closedEarly
      // The integrator's <timeout> 4: the script allows itself 2 s.
      const r = await deliver(`http://127.0.0.1:${DRIP}/wazuh?template=wazuh`)
      expect(r.stderr).toBe('')
      expect(r.status).toBe(1)
      // A minute of dripping; the post stops at 2 s. The margin is for a loaded machine.
      expect(r.ms).toBeLessThan(15_000)
      expect(logOf()).toContain('custom-skirl: could not post alert 1764.1 (rule 5902) to http://127.0.0.1:21301/wazuh: 127.0.0.1 did not finish answering within 2 s')
      expect(logOf()).not.toContain(TOKEN)
      // The script went away while the server was still answering.
      await new Promise((ok) => setTimeout(ok, 200))
      expect(closedEarly).toBe(before + 1)
    }, 30_000)
  }

  it('the connection check stops at its 10 s too', async () => {
    mode = 'status'
    expect((await configure(`http://127.0.0.1:${DRIP}/wazuh?template=wazuh`)).status).toBe(0)
    const r = await run(['--check-connection'])
    expect(r.status).toBe(1)
    expect(r.stdout.trim()).toBe('Failed: 127.0.0.1 did not finish answering within 10 s.')
    expect(r.ms).toBeLessThan(25_000)
  }, 40_000)

  it('gives up at its deadline on an https:// server that never starts the secure connection', async () => {
    // Silent after the connection: the TLS handshake waits on its first read.
    const silent = createTCP((sock) => sock.on('error', () => undefined))
    const held = new Set<Socket>()
    silent.on('connection', (s) => held.add(s))
    await listen(silent, DRIP + 1)
    try {
      // Certificates to check against, wherever this machine keeps its own.
      const ca = join(dir, 'ca.pem')
      writeFileSync(ca, rootCertificates.join('\n'))
      const r = await deliver(`https://127.0.0.1:${DRIP + 1}/wazuh?template=wazuh`, { SSL_CERT_FILE: ca })
      expect(r.status).toBe(1)
      expect(r.ms).toBeLessThan(15_000)
      expect(logOf()).toMatch(/127\.0\.0\.1 did (?:not answer|not finish answering) within 2 s/)
    } finally {
      for (const s of held) s.destroy()
      await close(silent)
    }
  }, 30_000)

  it('a server that answers at once is not held to it', async () => {
    const quick = createHTTP((req, res) => {
      req.resume()
      req.on('end', () => res.writeHead(200, { 'Content-Type': 'application/json' }).end('{}'))
    })
    await listen(quick, TARGET)
    try {
      const r = await deliver(`http://127.0.0.1:${TARGET}/wazuh?template=wazuh`)
      expect(r.status, r.stderr).toBe(0)
      expect(r.ms).toBeLessThan(10_000)
    } finally {
      await close(quick)
    }
  })
})

describe('SEC1 COMP3: no redirect is followed, and plain http to another machine is warned about', () => {
  // The redirecting server sends every request to the target, which records what reaches it.
  let redirect: Server | null = null
  let target: Server | null = null
  let code = 301
  const reached: { method: string; auth: string | undefined }[] = []

  beforeAll(async () => {
    target = createHTTP((req: IncomingMessage, res) => {
      reached.push({ method: req.method ?? '', auth: req.headers.authorization })
      req.resume()
      res.writeHead(200).end('{}')
    })
    redirect = createHTTP((req, res) => {
      req.resume()
      res.writeHead(code, { Location: `http://127.0.0.1:${TARGET}/elsewhere?auth=x` }).end()
    })
    await listen(target, TARGET)
    await listen(redirect, REDIRECT)
  })

  afterAll(async () => {
    await close(redirect)
    await close(target)
  })

  for (const c of [301, 302, 303, 307, 308]) {
    it(`HTTP ${c}: the alert and the token go nowhere else, and it says why`, async () => {
      code = c
      reached.length = 0
      const r = await deliver(`http://127.0.0.1:${REDIRECT}/wazuh?template=wazuh`)
      expect(r.status).toBe(1)
      expect(reached).toEqual([])
      expect(logOf()).toContain(`HTTP ${c}, a redirect to http://127.0.0.1:${TARGET}/elsewhere: the integration follows none`)
      expect(logOf()).not.toContain('auth=x')
      expect(logOf()).not.toContain(TOKEN)
    })
  }

  it('the connection check says so too', async () => {
    code = 302
    reached.length = 0
    expect((await configure(`http://127.0.0.1:${REDIRECT}/wazuh?template=wazuh`)).status).toBe(0)
    const r = await run(['--check-connection'])
    expect(r.status).toBe(1)
    expect(r.stdout).toMatch(/^Failed: HTTP 302, a redirect to http:\/\/127\.0\.0\.1:21303\/elsewhere: the integration follows none/)
    expect(reached).toEqual([])
  })

  it('a redirect to an address with control characters puts none on the screen', async () => {
    // A terminal's clipboard write (OSC 52) and a screen clear, in the host and the path; then one that does not parse.
    let location = ''
    const raw = createTCP((sock) => {
      let got = ''
      sock.on('data', (b) => {
        got += b.toString('latin1')
        if (whole(got)) sock.end(`HTTP/1.1 301 Moved\r\nLocation: ${location}\r\nContent-Length: 0\r\n\r\n`)
      })
      sock.on('error', () => undefined)
    })
    await listen(raw, DRIP + 10)
    try {
      expect((await configure(`http://127.0.0.1:${DRIP + 10}/wazuh?template=wazuh`)).status).toBe(0)
      for (const [to, says] of [
        ['http://ev\x1bil.example/\x1b]52;c;aGk=\x07\x1b[2J', /^Failed: HTTP 301, a redirect to http:\/\/ev\?il\.example\/\?\]52;c;aGk=\?\?\[2J: the integration follows none/],
        // Newer Pythons refuse the brackets; 3.9 reads a host out of them.
        ['http://[ev\x1b]52;c;aGk=\x07il/', /^Failed: HTTP 301, a redirect to (?:an address that does not parse|http:\/\/[\x21-\x7e]+): the integration follows none/],
      ] as const) {
        location = to
        const r = await run(['--check-connection'])
        expect(r.status).toBe(1)
        expect(r.stdout).toMatch(says)
        // Only printable characters and the line ends.
        expect([...r.stdout].filter((ch) => (ch < ' ' && ch !== '\n') || ch === '\x7f')).toEqual([])
      }
    } finally {
      await close(raw)
    }
  })

  it('warns about plain http:// to another machine, and still sends', async () => {
    // An address of this machine that is not the loopback, as a Skirl on the LAN would be.
    const lan = Object.values(networkInterfaces())
      .flat()
      .find((a) => a && a.family === 'IPv4' && !a.internal)?.address
    if (!lan) return // no such address here: the cases below still run
    const plain = createHTTP((req, res) => {
      reached.push({ method: req.method ?? '', auth: req.headers.authorization })
      req.resume()
      res.writeHead(200).end('{}')
    })
    await listen(plain, PLAIN, lan)
    try {
      const hook = `http://${lan}:${PLAIN}/wazuh?template=wazuh`
      const warning = wazuhPlainWarning(hook)
      expect(warning).toContain(`plain http:// to ${lan}, so the token`)
      const c = await configure(hook)
      expect(c.status).toBe(0)
      expect(c.stdout.trim().split('\n')).toEqual([expect.stringMatching(/^Added Skirl's block/), `${warning}.`])
      const s = await run(['--check-setup'])
      expect(s.stdout.split('\n')).toContain(warning)
      expect(s.stdout).not.toContain(`Wrong: ${warning}`)
      reached.length = 0
      const r = await deliver(hook)
      expect(r.status, r.stderr).toBe(0)
      expect(reached).toEqual([{ method: 'POST', auth: `Bearer ${TOKEN}` }])
    } finally {
      await close(plain)
    }
  })

  it('says nothing for this machine or for https', async () => {
    for (const hook of ['http://127.0.0.1:9/wazuh', 'http://localhost:9/wazuh', 'http://[::1]:9/wazuh', 'http://127.8.9.10:9/wazuh', 'https://notify.example.com/wazuh']) {
      expect(wazuhPlainWarning(hook), hook).toBe('')
      const c = await configure(`${hook}?template=wazuh`)
      expect(c.stdout.trim().split('\n'), hook).toHaveLength(1)
    }
    for (const hook of ['http://192.0.2.10/wazuh', 'http://notify.lan:8080/wazuh', 'http://[2001:db8::1]/wazuh', 'http://127.0.0.1.example/wazuh']) {
      const c = await configure(`${hook}?template=wazuh`)
      expect(c.stdout.trim().split('\n')[1], hook).toBe(`${wazuhPlainWarning(hook)}.`)
    }
  })
})

// RC1 review, 9: the files say their revision, a number of their own, in
// the User-Agent of every post, the connection check's too; Skirl reads it
// only from this product (internal/api/senders.go: filesOf).
describe('the files say their revision', () => {
  it('in the User-Agent of a delivery and of the connection check', async () => {
    const agents: (string | undefined)[] = []
    const s = createHTTP((req, res) => {
      agents.push(req.headers['user-agent'])
      req.resume()
      req.on('end', () => res.writeHead(200, { 'Content-Type': 'application/json' }).end('{}'))
    })
    await listen(s, 0) // any free port: nothing else here depends on it
    try {
      const port = (s.address() as AddressInfo).port
      const hook = `http://127.0.0.1:${port}/wazuh?template=wazuh`
      expect((await deliver(hook)).status).toBe(0)
      expect((await configure(hook)).status).toBe(0)
      expect((await run(['--check-connection'])).stdout).toMatch(/^OK: /)
      expect(WAZUH_REVISION).toBe(currentRevision(upgradesOf('wazuh') as SenderUpgrades))
      expect(agents).toEqual([`wazuh-custom-skirl/${WAZUH_REVISION}`, `wazuh-custom-skirl/${WAZUH_REVISION}`])
    } finally {
      await close(s)
    }
  })
})
