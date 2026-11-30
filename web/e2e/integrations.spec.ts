// SPDX-License-Identifier: AGPL-3.0-only

// The "Send to this topic" snippets, run for real (docs/specs/M6a.md,
// section 6). Each snippet's text is read from the app's own table
// (src/topic/snippets.ts), filled in as the page fills it, and run against
// a Skirl of its own behind TLS; the message must arrive with the title and
// text the table says. A snippet without a runner here fails the test, so
// none is shown that this did not run.
//
// - curl and the shell function: curl and sh as installed; Python: the
//   venv's interpreter without site-packages (standard library only).
// - Apprise: the CLI from `pip install apprise==2.3.0`.
// - Home Assistant: aiontfy==0.8.6 making the integration's calls
//   (e2e/integrations/home_assistant.py).
// - Uptime Kuma: the request its ntfy provider sends, reproduced from
//   server/notification-providers/ntfy.js at 2.5.12 (below).
//
// SKIRL_INT_VENV names a Python venv with apprise and aiontfy (the CI job
// makes it). TLS ends in this process with a certificate made for the run;
// curl, Python, Apprise and aiohttp are told to trust it through
// CURL_CA_BUNDLE, SSL_CERT_FILE and REQUESTS_CA_BUNDLE. Tokens and
// passwords never reach the test output: anything printed is redacted.
import { type ChildProcess, execFile, execFileSync, spawn } from 'node:child_process'
import { randomBytes } from 'node:crypto'
import { mkdirSync, mkdtempSync, openSync, readFileSync, rmSync } from 'node:fs'
import { request as httpsRequest } from 'node:https'
import { connect, type Server } from 'node:net'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { createServer as createTLSServer } from 'node:tls'
import { type APIRequestContext, expect, request, test } from '@playwright/test'
import { copyText, EXAMPLE, type Field, type Rendered, type SnippetId, type SnippetParams, SNIPPETS } from '../src/topic/snippets.ts'
import { publishTokenName } from '../src/topic/topicLib.ts'
import { runsIn } from './senderRuns.ts'
import { SETUP_HEADERS, skirlEnv } from './setupToken.ts'

const PORT = Number(process.env.SKIRL_E2E_INT_PORT ?? 18530)
const TLS_PORT = PORT + 1
const DIRECT = `http://127.0.0.1:${PORT}`
const SERVER = `https://localhost:${TLS_PORT}`
const VENV = process.env.SKIRL_INT_VENV ?? ''
const TOPIC = 'integrations'
const ADMIN = { username: 'ops', password: randomBytes(18).toString('base64url') }
const HASS = { username: 'hass', password: randomBytes(18).toString('base64url') }

test.skip(!VENV, 'SKIRL_INT_VENV must name a Python venv with apprise==2.3.0 and aiontfy==0.8.6')
test.describe.configure({ mode: 'serial' })

let skirl: ChildProcess | null = null
let tls: Server | null = null
let dir = ''
let admin: APIRequestContext
let token = ''
let secrets: string[] = []
const ran = new Set<SnippetId>()

/** Output with every secret of the run taken out. */
const redact = (s: string) => secrets.reduce((out, x) => (x ? out.split(x).join('[redacted]') : out), s)

test.beforeAll(async () => {
  test.setTimeout(60_000)
  dir = mkdtempSync(join(tmpdir(), 'skirl-e2e-int-'))
  execFileSync('openssl', [
    'req', '-x509', '-newkey', 'ec', '-pkeyopt', 'ec_paramgen_curve:P-256', '-nodes', '-days', '2',
    '-keyout', join(dir, 'key.pem'), '-out', join(dir, 'cert.pem'),
    '-subj', '/CN=localhost', '-addext', 'subjectAltName=DNS:localhost',
  ], { stdio: 'ignore' })
  mkdirSync('e2e-results', { recursive: true })
  const log = openSync('e2e-results/server-integrations.log', 'w')
  skirl = spawn(resolve(process.env.SKIRL_BIN ?? '../skirl-e2e'), ['serve', '--listen', `127.0.0.1:${PORT}`, '--data-dir', join(dir, 'data')], {
    stdio: ['ignore', log, log],
    env: skirlEnv(),
  })
  // TLS ends here; the bytes go on to Skirl as they are (WebSockets too).
  tls = createTLSServer({ key: readFileSync(join(dir, 'key.pem')), cert: readFileSync(join(dir, 'cert.pem')) }, (client) => {
    const up = connect(PORT, '127.0.0.1')
    const end = () => {
      client.destroy()
      up.destroy()
    }
    client.on('error', end).on('close', end)
    up.on('error', end).on('close', end)
    client.pipe(up).pipe(client)
  })
  await new Promise<void>((ok) => tls?.listen(TLS_PORT, '127.0.0.1', ok))
  for (let i = 0; ; i++) {
    try {
      if ((await fetch(`${DIRECT}/v1/health`)).ok) break
    } catch {
      if (i > 100) throw new Error('Skirl did not start (see e2e-results/server-integrations.log)')
    }
    await new Promise((r) => setTimeout(r, 100))
  }

  // The admin, the stored public address (what the snippets show), a
  // private topic, and a member for Home Assistant to sign in as.
  admin = await request.newContext({ baseURL: DIRECT })
  expect((await admin.post('/api/v1/setup/admin', { data: ADMIN, headers: SETUP_HEADERS })).status()).toBe(201)
  expect((await admin.put('/api/v1/setup/address', { data: { base_url: SERVER } })).status()).toBe(200)
  expect((await admin.post('/api/v1/topics', { data: { name: TOPIC, visibility: 'private' } })).status()).toBe(201)
  expect((await admin.post('/api/v1/users', { data: { ...HASS, can_create_topics: false } })).status()).toBe(201)
  expect((await admin.put(`/api/v1/topics/${TOPIC}/access/${HASS.username}`, { data: { can_read: true, can_publish: true } })).status()).toBe(200)
  // What "New token" on the page does (src/topic/SendTab.tsx).
  const res = await admin.post('/api/v1/tokens', { data: { name: publishTokenName(TOPIC), topic: TOPIC, can_read: false, can_publish: true } })
  expect(res.status()).toBe(201)
  token = ((await res.json()) as { token: string }).token
  secrets = [token, ADMIN.password, HASS.password]
})

test.afterAll(async () => {
  await admin?.dispose()
  tls?.close()
  skirl?.kill('SIGTERM')
  if (dir) rmSync(dir, { recursive: true, force: true })
})

const params = (): SnippetParams => ({ server: SERVER, topic: TOPIC, token, username: HASS.username })

/** What every client is told to trust: the run's certificate. */
function trustEnv(): NodeJS.ProcessEnv {
  const ca = join(dir, 'cert.pem')
  return { ...process.env, CURL_CA_BUNDLE: ca, SSL_CERT_FILE: ca, REQUESTS_CA_BUNDLE: ca, PATH: `${VENV}/bin:${process.env.PATH}` }
}

function run(cmd: string, args: string[], env: NodeJS.ProcessEnv): Promise<string> {
  return new Promise((ok, fail) => {
    execFile(cmd, args, { env, timeout: 30_000 }, (err, stdout, stderr) => {
      if (err) fail(new Error(redact(`${cmd} failed (${err.code ?? err.signal}): ${stderr} ${stdout}`)))
      else ok(stdout)
    })
  })
}

const code = (r: Rendered) => {
  expect(r.kind).toBe('code')
  return r.kind === 'code' ? r.text : ''
}

/** The labelled values of a form or of steps. */
function fieldsOf(r: Rendered): Record<string, string> {
  const fields: Field[] = r.kind === 'fields' ? r.fields : r.kind === 'steps' ? r.steps.flatMap((s) => s.fields ?? []) : []
  return Object.fromEntries(fields.map((f) => [f.label, f.value]))
}

type Msg = { id: string; title?: string; message?: string; priority?: number; tags?: string[]; actions?: { action: string; label: string; url?: string }[] }

async function newest(): Promise<Msg | undefined> {
  const res = await admin.get(`/api/v1/messages?topic=${TOPIC}`)
  return ((await res.json()) as { messages: Msg[] }).messages[0]
}

/** Runs fn and returns the message it published. */
async function arrives(fn: () => Promise<unknown>): Promise<Msg> {
  const before = (await newest())?.id
  await fn()
  let m: Msg | undefined
  await expect.poll(async () => (m = await newest())?.id, { message: 'a new message in the topic', timeout: 10_000 }).not.toBe(before)
  return m as Msg
}

// Uptime Kuma 2.5.12, reproduced. The form's values become the
// notification object (src/components/notifications/Ntfy.vue: the field
// names, Priority a number input, the authentication methods and their
// labels); send() is server/notification-providers/ntfy.js; the Test
// button's text is notification.name + " Testing" (server/server.js:1612).
const KUMA_AUTH: Record<string, string> = { None: 'none', 'Username and Password': 'usernamePassword', 'Access Token': 'accessToken' }
const DOWN = 0
const UP = 1
type Kuma = { name: string; ntfyserverurl: string; ntfytopic: string; ntfyPriority: number; ntfyPriorityDown: number; ntfyAuthenticationMethod: string; ntfyaccesstoken: string }
type Monitor = { name: string; url: string; tags: { name: string; value: string }[] }

function kumaFrom(f: Record<string, string>): Kuma {
  return {
    name: f['Friendly Name'],
    ntfyserverurl: f['Server URL'],
    ntfytopic: f['ntfy Topic'],
    ntfyPriority: Number(f.Priority),
    // Ntfy.vue, mounted(): 5 unless set; the steps set it.
    ntfyPriorityDown: Number(f['Priority for DOWN-events'] ?? 5),
    ntfyAuthenticationMethod: KUMA_AUTH[f['Authentication Method']],
    ntfyaccesstoken: f['Access Token'],
  }
}

/** ntfy.js send(), without templates, icon or X-Call (none set). */
async function kumaSend(n: Kuma, msg: string, monitor: Monitor | null = null, heartbeat: { status: number; msg: string } | null = null) {
  const headers: Record<string, string> = {}
  if (n.ntfyAuthenticationMethod === 'accessToken') headers.Authorization = 'Bearer ' + n.ntfyaccesstoken
  if (heartbeat === null) {
    const title = (monitor?.name || n.ntfytopic) + ' [Uptime-Kuma]'
    return axiosPost(n.ntfyserverurl, { topic: n.ntfytopic, title, message: msg, priority: n.ntfyPriority, tags: ['test_tube'] }, headers)
  }
  let tags: string[] = []
  let status = 'unknown'
  let priority = n.ntfyPriority || 4
  if (heartbeat.status === DOWN) {
    tags = ['red_circle']
    status = 'Down'
    priority = n.ntfyPriorityDown || (priority === 5 ? priority : priority + 1)
  } else if (heartbeat.status === UP) {
    tags = ['green_circle']
    status = 'Up'
  }
  if (monitor?.tags) tags = tags.concat(monitor.tags.map((t) => (t.value ? `${t.name}: ${t.value}` : t.name)))
  const data: Record<string, unknown> = { topic: n.ntfytopic, message: heartbeat.msg, priority, title: `${monitor?.name} ${status} [Uptime-Kuma]`, tags }
  if (monitor?.url && monitor.url !== 'https://') data.actions = [{ action: 'view', label: 'Open ' + monitor.name, url: monitor.url }]
  return axiosPost(n.ntfyserverurl, data, headers)
}

/** axios.post(url, object, { headers }) with axios 0.32.0 (package-lock.json at 2.5.12): JSON and its default headers. */
function axiosPost(url: string, body: unknown, headers: Record<string, string>): Promise<number> {
  const data = JSON.stringify(body)
  return new Promise((ok, fail) => {
    const req = httpsRequest(
      url,
      {
        method: 'POST',
        ca: readFileSync(join(dir, 'cert.pem')),
        headers: { Accept: 'application/json, text/plain, */*', 'Content-Type': 'application/json', 'User-Agent': 'axios/0.32.0', 'Content-Length': Buffer.byteLength(data), ...headers },
      },
      (res) => {
        res.resume()
        res.on('end', () => ((res.statusCode ?? 0) < 400 ? ok(res.statusCode ?? 0) : fail(new Error(`Uptime Kuma's request: HTTP ${res.statusCode}`))))
      },
    )
    req.on('error', (e) => fail(new Error(redact(String(e)))))
    req.end(data)
  })
}

/** How each snippet is run; the table's every entry must have one. */
const RUNNERS: Record<SnippetId, (r: Rendered) => Promise<void>> = {
  curl: async (r) => void (await run('sh', ['-c', code(r)], trustEnv())),
  // As copied: no SKIRL_TOKEN in the environment (docs/specs/T3.md, item 19).
  shell: async (r) => {
    const { SKIRL_TOKEN: _, ...env } = trustEnv()
    await run('sh', ['-c', code(r)], env)
  },
  // Standard library only: -S loads no site-packages at all (the venv's
  // apprise and aiontfy included), -I no user packages or PYTHON* settings.
  python: async (r) => void (await run(join(VENV, 'bin', 'python'), ['-I', '-S', '-c', code(r)], trustEnv())),
  apprise: async (r) => void (await run('sh', ['-c', code(r)], trustEnv())),
  'uptime-kuma': async (r) => {
    const n = kumaFrom(fieldsOf(r))
    expect(n.ntfyAuthenticationMethod).toBe('accessToken')
    await kumaSend(n, `${n.name} Testing`)
  },
  'home-assistant': async (r) => {
    const f = fieldsOf(r)
    const out = await run(join(VENV, 'bin', 'python'), ['-I', 'e2e/integrations/home_assistant.py', f['Service URL'], f.Username, f.Topic, EXAMPLE.title, EXAMPLE.message], {
      ...trustEnv(),
      HA_PASSWORD: HASS.password,
    })
    const got = JSON.parse(out) as { account: string; role: string; version: string | null; received: { title: string; message: string }[] }
    // A member: GET /v1/version is 401, which Home Assistant takes as "not shown".
    expect(got).toMatchObject({ account: HASS.username, role: 'user', version: null })
    expect(got.received).toEqual([{ ...EXAMPLE, topic: TOPIC }])
  },
}

for (const s of SNIPPETS) {
  test(`${s.label}: the snippet as shown delivers the message`, async () => {
    const p = params()
    const r = s.render(p)
    if (s.usesToken) expect(copyText(r)).toContain(token)
    const m = await arrives(() => RUNNERS[s.id](r))
    expect({ title: m.title, message: m.message }).toEqual(s.arrives(p))
    ran.add(s.id)
  })
}

test('Uptime Kuma: what it sends for a monitor going down and up', async () => {
  const n = kumaFrom(fieldsOf(SNIPPETS.find((s) => s.id === 'uptime-kuma')!.render(params())))
  const monitor: Monitor = { name: 'NAS', url: 'https://nas.example.com', tags: [{ name: 'home', value: '' }] }
  const down = await arrives(() => kumaSend(n, '', monitor, { status: DOWN, msg: 'connect ECONNREFUSED 10.0.0.5:5000' }))
  expect(down).toMatchObject({
    title: 'NAS Down [Uptime-Kuma]',
    message: 'connect ECONNREFUSED 10.0.0.5:5000',
    priority: 4, // high: docs/specs/T3.md, item 18
    tags: ['red_circle', 'home'],
    actions: [{ action: 'view', label: 'Open NAS', url: 'https://nas.example.com' }],
  })
  const up = await arrives(() => kumaSend(n, '', monitor, { status: UP, msg: '200 - OK' }))
  expect(up).toMatchObject({ title: 'NAS Up [Uptime-Kuma]', message: '200 - OK', priority: 3, tags: ['green_circle', 'home'] })
  // The Test button's message: Priority, as Up.
  const tested = await arrives(() => kumaSend(n, `${n.name} Testing`))
  expect(tested).toMatchObject({ message: 'Skirl Testing', priority: 3, tags: ['test_tube'] })
})

test('Home Assistant made its own token, which shows in the person’s token list', async () => {
  const res = await admin.get(`/api/v1/tokens?user=${HASS.username}`)
  const names = ((await res.json()) as { name: string; can_read: boolean; can_publish: boolean }[]).map((t) => t.name)
  expect(names).toEqual(['Home Assistant'])
})

test('every snippet in the table ran', () => {
  expect([...ran].sort()).toEqual(SNIPPETS.map((s) => s.id).sort())
  expect([...ran].sort()).toEqual(runsIn('integrations.spec.ts'))
})
