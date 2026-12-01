// SPDX-License-Identifier: AGPL-3.0-only

// The connection test behind real nginx, Caddy and Traefik in Docker
// (docs/specs/M5.md, section 8). Skipped when Docker is not available,
// except in CI and make e2e-proxies (SKIRL_E2E_PROXIES), where that fails.
//
// TLS ends at the proxy with a test certificate the browser is told to
// trust (by its key, --ignore-certificate-errors-spki-list); the browser
// maps notify.test to 127.0.0.1. Every proxy configuration is built from
// the app's own fix table, or from what the wizard shows on the page.
// Added around it, as test scaffolding only: the TLS lines naming the test
// certificate, where Skirl is (for <skirl-host>:8080), and for Traefik its
// entry point and file provider.
import { spawnSync } from 'node:child_process'
import { randomBytes } from 'node:crypto'
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { createServer } from 'node:http'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { type APIRequestContext, type Browser, chromium, type Page, request } from '@playwright/test'
import { nginxRedirect, nginxServer } from '../src/setup/deployExamples.ts'
import { caddyFull, NGINX_LINES, nginxLines, SKIRL_ADDRESS, traefikFull, traefikTrusted } from '../src/setup/fixes.ts'
import { coversPrivateNetworks } from '../src/setup/trustList.ts'
import { axe, expect, test, watch } from './helpers.ts'
import {
  DIRECT,
  dockerAvailable,
  E2E_ID,
  HOST,
  IMAGES,
  makeCerts,
  makeNetwork,
  nginx,
  nginxConf,
  ORIGIN,
  PROXY_HTTP_PORT,
  PROXY_PORT,
  pullImages,
  removeProxies,
  runProxy,
  spkiHash,
  startSkirl,
  traefikCert,
  UPSTREAM,
} from './proxies.ts'
import {
  caddyRun,
  diskFull,
  DOWN,
  expectFailedAsMeant,
  FILE_KEPT,
  failEverything,
  found,
  type Lab,
  leakedLines,
  newSecrets,
  nginxRun,
  openLab,
  traefikRun,
  upstreamOf,
} from './proxyLogs.ts'
import { offlineArgs } from './offline.ts'
import { SETUP_HEADERS } from './setupToken.ts'

const ADMIN = { username: 'proxyadmin', password: randomBytes(18).toString('base64url') }
const CHECKS = ['https', 'address', 'host', 'scheme', 'visitor-address', 'websocket', 'stream'] as const

// Independent tests: each starts its own proxy and resets proxy mode, so
// one failing does not hide the others.
test.skip(!process.env.SKIRL_E2E_PROXIES && !dockerAvailable(), 'needs Docker (CI sets SKIRL_E2E_PROXIES, so there a missing Docker fails)')

let certs = ''
let browser: Browser
let skirl: { stop: () => void } | null = null
let direct: APIRequestContext
let defaultTrusted: string[] = []

test.beforeAll(async () => {
  test.setTimeout(300_000) // the first run pulls the images
  removeProxies()
  pullImages()
  certs = makeCerts()
  // The browser trusts the test certificate and finds notify.test here.
  // The network log (default capture: no cookies or credentials) says why
  // the browser ends a connection, when a check fails.
  mkdirSync('e2e-results/proxies', { recursive: true })
  browser = await chromium.launch({
    args: [
      ...offlineArgs([HOST]),
      `--ignore-certificate-errors-spki-list=${spkiHash(certs)}`,
      `--log-net-log=${resolve(`e2e-results/proxies/netlog-${process.pid}-${Date.now()}.json`)}`,
    ],
  })
  skirl = await startSkirl()
  direct = await request.newContext({ baseURL: DIRECT })
  expect((await direct.post('/api/v1/setup/admin', { data: { username: ADMIN.username, password: ADMIN.password }, headers: SETUP_HEADERS })).status()).toBe(201)
  expect((await direct.put('/api/v1/setup/address', { data: { base_url: ORIGIN } })).status()).toBe(200)
  const st = (await (await direct.get('/api/v1/setup/state')).json()) as { settings: { proxy_trusted: { value: string[] } } }
  defaultTrusted = st.settings.proxy_trusted.value
  // A new Skirl trusts this machine only (SEC2, AUTH2).
  expect(defaultTrusted).toEqual(['127.0.0.0/8', '::1'])
})

test.afterAll(async () => {
  removeProxies()
  await direct?.dispose()
  await browser?.close()
  skirl?.stop()
  if (certs) rmSync(certs, { recursive: true, force: true })
})

test.beforeEach(async () => {
  // Each test starts with proxy mode off and the default trusted list.
  expect((await direct.put('/api/v1/setup/proxy', { data: { enabled: false, trusted: defaultTrusted } })).status()).toBe(200)
})

test.afterEach(() => removeProxies())

/**
 * Proxy mode on without the wizard, for the tests about the other checks.
 * Which address a proxy container connects from depends on Docker (Docker
 * Desktop: this machine; Linux: the container's own, on a bridge network),
 * so this trusts every private network, as Skirl did before 1.0.0-test.12.
 * "Trust this proxy" (trust below) records the one proxy instead.
 */
async function trustDirectly() {
  const everyPrivateNetwork = [...defaultTrusted, '10.0.0.0/8', '172.16.0.0/12', '192.168.0.0/16']
  expect((await direct.put('/api/v1/setup/proxy', { data: { enabled: true, trusted: everyPrivateNetwork } })).status()).toBe(200)
}

/**
 * A failed WebSocket handshake is what the websocket check provokes on
 * purpose when the proxy does not pass upgrades; the browser logs it.
 */
function unexpected(problems: string[]): string[] {
  return problems.filter((p) => !/WebSocket connection to 'wss:\/\/[^']+\/api\/v1\/setup\/ws' failed/.test(p))
}

/** Signs in through the proxy and opens the connection test. */
async function connectionTest(theme: 'dark' | 'light' = 'dark') {
  const ctx = await browser.newContext({ viewport: { width: 1440, height: 1100 }, colorScheme: theme, deviceScaleFactor: 1 })
  await ctx.addInitScript((t) => {
    try {
      localStorage.setItem('skirl.theme', t)
    } catch {
      /* not the app's document */
    }
  }, theme)
  const problems = await watch(ctx)
  const page = await ctx.newPage()
  await page.goto(`${ORIGIN}/login`)
  await page.getByLabel('Username', { exact: true }).fill(ADMIN.username)
  await page.getByLabel('Password', { exact: true }).fill(ADMIN.password)
  await page.getByRole('button', { name: 'Sign in' }).click()
  await expect(page).toHaveURL(/\/inbox/)
  await page.goto(`${ORIGIN}/setup?step=3`)
  await done(page)
  return { ctx, page, problems }
}

/** Waits for a run of the checks to finish. */
async function done(page: Page) {
  await expect(page.locator('.check-line[data-status="running"]')).toHaveCount(0, { timeout: 15_000 })
  await expect(page.getByRole('button', { name: /^(Check again|Checking…)$/ })).toHaveText('Check again', { timeout: 15_000 })
}

async function statuses(page: Page): Promise<Record<string, string>> {
  const out: Record<string, string> = {}
  for (const id of CHECKS) out[id] = (await page.locator(`.check-line[data-check="${id}"]`).getAttribute('data-status')) ?? ''
  return out
}

/** "Check again", and the run it starts. */
async function checkAgain(page: Page) {
  const probed = page.waitForResponse((r) => r.url().endsWith('/api/v1/setup/probe'))
  await page.getByRole('button', { name: 'Check again' }).click()
  await probed
  await done(page)
}

/**
 * "Trust this proxy": the setting saved, then the checks run again. What it
 * saved is the proxy it saw (its address, or its Docker network) beside this
 * machine, never a whole private network (SEC2, AUTH2).
 */
async function trust(page: Page) {
  const saved = page.waitForResponse((r) => r.url().endsWith('/api/v1/setup/proxy') && r.request().method() === 'PUT')
  const probed = page.waitForResponse((r) => r.url().endsWith('/api/v1/setup/probe'))
  await page.getByRole('button', { name: 'Trust this proxy' }).click()
  const res = await saved
  expect(res.status()).toBe(200)
  const list = ((await res.json()) as { proxy_trusted: { value: string[] } }).proxy_trusted.value
  expect(list.slice(0, defaultTrusted.length)).toEqual(defaultTrusted)
  expect(list.length).toBeLessThanOrEqual(defaultTrusted.length + 1)
  expect(coversPrivateNetworks(list)).toBe(false)
  for (const wide of ['10.0.0.0/8', '172.16.0.0/12', '192.168.0.0/16', 'fc00::/7']) expect(list).not.toContain(wide)
  await probed
  await done(page)
}

const allPass = Object.fromEntries(CHECKS.map((c) => [c, 'pass']))

test('nginx with only proxy_pass: host, scheme, visitor address and WebSocket fail, and the fix is shown', async () => {
  const proxy = await nginx(certs, nginxConf([]))
  for (const theme of ['dark', 'light'] as const) {
    const { ctx, page, problems } = await connectionTest(theme)
    expect(await statuses(page)).toEqual({
      https: 'pass',
      address: 'pass',
      host: 'fail',
      scheme: 'fail',
      'visitor-address': 'warn',
      websocket: 'fail',
      stream: 'pass',
    })
    await expect(page.getByText('browser → nginx → server')).toBeVisible()
    await expect(page.locator('.fix-snippet .code-head')).toContainText('nginx · location /')
    // Only the lines the failed checks need, in the table's order.
    await expect(page.locator('.fix-snippet pre.code')).toHaveText(nginxLines(['host', 'scheme', 'visitor-address', 'websocket']).join('\n'))
    await page.mouse.move(0, 0)
    await page.screenshot({ path: `e2e-results/screenshots/wizard-step3-nginx-1440-${theme}.png`, fullPage: true })
    await axe(page, `connection test behind nginx (${theme})`)
    await ctx.close()
    expect(unexpected(problems)).toEqual([])
  }
  proxy.stop()
})

test('the same nginx with exactly the lines the wizard showed: after "Trust this proxy", every check passes', async () => {
  let proxy = await nginx(certs, nginxConf([]))
  const { ctx, page, problems } = await connectionTest()
  const shown = (await page.locator('.fix-snippet pre.code').innerText()).split('\n')
  proxy.stop()
  proxy = await nginx(certs, nginxConf(shown))

  await checkAgain(page)
  // The proxy now sends the headers; Skirl has to trust it.
  const before = await statuses(page)
  expect(before.host).toBe('pass')
  expect(before.websocket).toBe('pass')
  expect(before.scheme).toBe('fail')
  expect(before['visitor-address']).toBe('warn')
  await trust(page)
  expect(await statuses(page)).toEqual(allPass)
  await expect(page.getByRole('button', { name: 'Continue', exact: true })).toBeVisible()
  // Still signed in: the session moved to the HTTPS cookie.
  expect(await page.evaluate(async () => (await fetch('/api/v1/auth/me')).status)).toBe(200)
  await ctx.close()
  expect(unexpected(problems)).toEqual([])
  proxy.stop()
})

test('nginx that buffers despite X-Accel-Buffering: the stream check fails, and the line shown fixes it', async () => {
  await trustDirectly()
  const good = nginxLines(['host', 'scheme', 'visitor-address', 'websocket'])
  let proxy = await nginx(certs, nginxConf([...good, 'proxy_buffering on;', 'proxy_ignore_headers X-Accel-Buffering;']))
  const { ctx, page, problems } = await connectionTest()
  expect(await statuses(page)).toEqual({ ...allPass, stream: 'fail' })
  await expect(page.locator('.check-line[data-check="stream"] .check-line-found')).toContainText('The two test events, sent 2 seconds apart, arrived together.')
  const shown = (await page.locator('.fix-snippet pre.code').innerText()).split('\n')
  expect(shown).toEqual(['proxy_buffering off;'])
  await expect(page.locator('.fix-note').first()).toContainText('change that line instead')
  proxy.stop()
  // As the note says: the existing proxy_buffering line changes.
  proxy = await nginx(certs, nginxConf([...good, ...shown, 'proxy_ignore_headers X-Accel-Buffering;']))
  await checkAgain(page)
  expect(await statuses(page)).toEqual(allPass)
  await ctx.close()
  expect(unexpected(problems)).toEqual([])
  proxy.stop()
})

test('nginx with the full example: every check passes once trusted', async () => {
  await trustDirectly()
  // The same server block as deploy/nginx/skirl.conf (src/setup/deployExamples.ts).
  const proxy = await nginx(certs, nginxServer(HOST, UPSTREAM, '/certs/cert.pem', '/certs/key.pem'))
  const { ctx, page, problems } = await connectionTest()
  expect(await statuses(page)).toEqual(allPass)
  await ctx.close()
  expect(unexpected(problems)).toEqual([])
  proxy.stop()
})

test('Caddy with the full Caddyfile: nothing fails once trusted', async () => {
  const site = caddyFull(HOST).text.replace(SKIRL_ADDRESS, UPSTREAM)
  // The test certificate instead of Let's Encrypt.
  const caddyfile = site.replace(`${HOST} {\n`, `${HOST} {\n\ttls /certs/cert.pem /certs/key.pem\n`)
  const proxy = await runProxy({ image: IMAGES.caddy, files: { Caddyfile: caddyfile }, mount: '/etc/caddy', certs })
  const { ctx, page, problems } = await connectionTest()
  await expect(page.getByText('browser → Caddy → server')).toBeVisible()
  const before = await statuses(page)
  expect(Object.entries(before).filter(([, s]) => s === 'fail' || s === 'warn').map(([id]) => id).sort()).toEqual(['scheme', 'visitor-address'])
  await trust(page)
  expect(await statuses(page)).toEqual(allPass)
  await ctx.close()
  expect(unexpected(problems)).toEqual([])
  proxy.stop()
})

const traefikStatic = (entry: string) =>
  [`entryPoints:`, `  ${entry}:`, `    address: ":${entry === 'web' ? 80 : 443}"`, 'providers:', '  file:', '    filename: /etc/traefik/dynamic.yml', 'log:', '  level: ERROR', ''].join('\n')

test('Traefik with the minimal router: nothing fails once trusted', async () => {
  const router = traefikFull(HOST).text.replace(SKIRL_ADDRESS, UPSTREAM)
  const proxy = await runProxy({
    image: IMAGES.traefik,
    files: { 'traefik.yml': traefikStatic('websecure'), 'dynamic.yml': `${router}\n${traefikCert}` },
    mount: '/etc/traefik',
    certs,
  })
  const { ctx, page, problems } = await connectionTest()
  await expect(page.getByText('browser → Traefik → server')).toBeVisible()
  const before = await statuses(page)
  expect(Object.entries(before).filter(([, s]) => s === 'fail' || s === 'warn').map(([id]) => id).sort()).toEqual(['scheme', 'visitor-address'])
  await trust(page)
  expect(await statuses(page)).toEqual(allPass)
  await ctx.close()
  expect(unexpected(problems)).toEqual([])
  proxy.stop()
})

test('Traefik behind nginx: scheme fails until Traefik trusts nginx, with the entry point lines shown', async () => {
  await trustDirectly()
  const subnet = makeNetwork()
  // Traefik on plain HTTP inside the network, behind nginx with the full lines.
  const router = ['http:', '  routers:', '    skirl:', `      rule: Host(\`${HOST}\`)`, '      service: skirl', '  services:', '    skirl:', '      loadBalancer:', '        servers:', `          - url: http://${UPSTREAM}`, ''].join('\n')
  let traefik = await runProxy({
    image: IMAGES.traefik,
    files: { 'traefik.yml': traefikStatic('web'), 'dynamic.yml': router },
    mount: '/etc/traefik',
    certs,
    name: `skirl-e2e-proxy-back${E2E_ID}`,
    publish: false,
    network: true,
  })
  const front = nginxConf(nginxLines(['host', 'scheme', 'visitor-address', 'websocket']), `skirl-e2e-proxy-back${E2E_ID}:80`)
  const runFront = () => runProxy({ image: IMAGES.nginx, files: { 'default.conf': front }, mount: '/etc/nginx/conf.d', certs, network: true })
  let nginxFront = await runFront()
  const { ctx, page, problems } = await connectionTest()
  const before = await statuses(page)
  expect(before.scheme).toBe('fail')
  await expect(page.getByText('browser → Traefik → server')).toBeVisible()
  const shown = await page.locator('.fix-snippet pre.code').first().innerText()
  expect(shown).toBe(traefikTrusted().text)

  // The entry point lines, filled in: its name and the front proxy's network.
  const trusted = shown.replace('<entry point>', 'web').replace('<address of the proxy in front>', subnet)
  const staticConf = trusted.replace('  web:\n', '  web:\n    address: ":80"\n') + '\nproviders:\n  file:\n    filename: /etc/traefik/dynamic.yml\n'
  traefik.stop()
  nginxFront.stop()
  traefik = await runProxy({
    image: IMAGES.traefik,
    files: { 'traefik.yml': staticConf, 'dynamic.yml': router },
    mount: '/etc/traefik',
    certs,
    name: `skirl-e2e-proxy-back${E2E_ID}`,
    publish: false,
    network: true,
  })
  // nginx looks Traefik's address up when it starts.
  nginxFront = await runFront()
  await checkAgain(page)
  expect(await statuses(page)).toEqual(allPass)
  await ctx.close()
  expect(unexpected(problems)).toEqual([])
  traefik.stop()
  nginxFront.stop()
})

// Uploads (found in RC1): nginx refuses a body over 1 MB with a 413 of its
// own unless client_max_body_size says otherwise, so the shipped nginx sets
// 0 and Skirl's own Largest file (15 MB unless changed) decides. Caddy and
// Traefik have no limit of their own. A 5 MB file goes through each as
// shipped; nginx as test.14 shipped it, without the line, is the control.
test('a file over 1 MB goes through the shipped nginx, Caddy and Traefik', async () => {
  test.setTimeout(180_000)
  const dir = mkdtempSync(join(tmpdir(), 'skirl-e2e-upload-'))
  const file = join(dir, 'big.bin')
  writeFileSync(file, randomBytes(5_000_000))
  /** Sends the file to a topic through the proxy as the admin (the password on curl's standard input): the status, and the stored file's size. */
  const upload = () => {
    const r = spawnSync(
      'curl',
      ['-s', '--cacert', join(certs, 'cert.pem'), '-K', '-', '-T', file, '-H', 'Filename: big.bin', '-w', '\n%{http_code}', '--resolve', `${HOST}:${PROXY_PORT}:127.0.0.1`, `${ORIGIN}/rc1-uploads`],
      { encoding: 'utf8', input: `user = "${ADMIN.username}:${ADMIN.password}"\n`, timeout: 60_000 },
    )
    const lines = r.stdout.trim().split('\n')
    const code = lines.pop() ?? ''
    let size = -1
    try {
      size = (JSON.parse(lines.join('\n')) as { attachment?: { size?: number } }).attachment?.size ?? -1
    } catch {
      /* a proxy's own page */
    }
    return { code, size }
  }
  try {
    for (const [name, run] of [['nginx', nginxRun(certs, UPSTREAM)], ['Caddy', caddyRun(certs, UPSTREAM)], ['Traefik', traefikRun(certs, UPSTREAM)]] as const) {
      const proxy = await runProxy(run)
      try {
        expect(upload(), name).toEqual({ code: '200', size: 5_000_000 })
      } finally {
        proxy.stop()
      }
    }
    const test14 = nginxServer(HOST, UPSTREAM, '/certs/cert.pem', '/certs/key.pem')
      .split('\n')
      .filter((l) => !l.includes('client_max_body_size'))
      .join('\n')
    const proxy = await nginx(certs, test14)
    try {
      expect(upload().code, 'nginx without client_max_body_size').toBe('413')
    } finally {
      proxy.stop()
    }
  } finally {
    rmSync(dir, { recursive: true, force: true })
  }
})

// AUTH6 (docs/security/review-2026-11.md) and RC1 1.1: with the
// configurations Skirl ships, no secret reaches any log of the proxy,
// whatever fails: a receipt token or a file's id in the path, ?auth= in the
// query, a token in a header. Each proxy as shipped (nginx with its main
// error log at info, so that the shipped server blocks hold whatever
// nginx.conf says; Caddy and Traefik at their default levels) gets every
// secret-bearing address with Skirl answering (it refuses them), with Skirl
// down, and with an upstream that resets, cuts a stream short or never
// answers; bad requests and plain HTTP on the HTTPS port; port 80; and for
// nginx a body it cannot write to disk (as on a full disk, logged at crit).
// Then every log: what the container printed and every file in it. The
// control below shows the same search finds what test.14's nginx and Caddy
// wrote. The runs are in proxyLogs.ts.
test.describe('RC1 1.1: the proxies write no secret to any log', () => {
  let lab: Lab
  test.beforeAll(async () => {
    lab = await openLab(certs)
  })
  test.afterAll(async () => {
    await lab?.close()
  })

  for (const [name, run] of [['nginx', nginxRun], ['Caddy', caddyRun], ['Traefik', traefikRun]] as const) {
    test(`${name} as shipped, whatever fails`, async () => {
      test.setTimeout(300_000)
      for (const upstream of ['skirl', 'down', 'broken'] as const) {
        const s = newSecrets()
        const extra: Record<string, string> = {}
        const r = await failEverything(lab, run(certs, upstreamOf[upstream]), upstream, s, name === 'nginx' && upstream === 'skirl' ? diskFull(lab, s, extra) : undefined)
        expectFailedAsMeant(name, upstream, { ...r.answers, ...extra }, s)
        expect(found(r.printed, s), `${name}, ${upstream}: what it printed holds a secret:\n${leakedLines(r.printed, s).join('\n')}`).toEqual([])
        expect(r.files, `${name}, ${upstream}: files holding a secret`).toEqual([])
        if (name === 'nginx' && upstream === 'skirl') expect(extra.diskFull, 'nginx could not buffer the file').toBe('500')
        // nginx's own log is on: it writes its start, not Skirl's requests.
        if (name === 'nginx') expect(r.printed).toContain('start worker process')
        // Caddy still logs each failure, its address cut as Skirl's log cuts it, without headers.
        if (name === 'Caddy' && upstream === 'down') {
          for (const uri of ['/api/v1/receipts/…?…', '/api/v1/receipts/…/key', '/api/v1/receipts/…/failure?…', `/file/${FILE_KEPT}…?…`, `/api/v1/files/${FILE_KEPT}…`, '/alerts?…']) {
            expect(r.printed).toContain(`"uri":"${uri}"`)
          }
          expect(r.printed).not.toContain('"headers"')
        }
      }
    })
  }

  // The control: the configurations as 1.0.0-test.14 shipped them leak, and
  // the search above finds it. nginx with its two lines in location / only,
  // errors from crit up: a bad request goes to nginx.conf's access log (as
  // the image ships it) and error log (here at info), and a file it cannot
  // buffer goes to location /'s own error log at crit, request line and
  // all. Caddy
  // filtering only the query: the receipt token and the file's id
  // in the path, and the headers. Traefik with an access log of its own (not
  // Skirl's to change): every address whole.
  test("the control: test.14's nginx and Caddy, and Traefik's access log, write the secrets", async () => {
    test.setTimeout(300_000)
    const test14 = (lines: string[]) => [...lines, 'access_log off;', 'error_log /var/log/nginx/error.log crit;']
    const nginxConf14 = (upstream: string) =>
      `server {\n    listen 80;\n    server_name ${HOST};\n${test14([]).map((l) => `    ${l}`).join('\n')}\n    return 301 https://$host$request_uri;\n}\n\n` +
      nginxConf(test14(NGINX_LINES.map((l) => l.line)), upstream)
    let s = newSecrets()
    const extra: Record<string, string> = {}
    const n = await failEverything(lab, nginxRun(certs, UPSTREAM, nginxConf14(UPSTREAM)), 'skirl', s, diskFull(lab, s, extra))
    expect(extra.diskFull, 'nginx could not buffer the file').toBe('500')
    const nLines = leakedLines(n.printed, s)
    test.info().annotations.push({ type: 'nginx as test.14 shipped it', description: nLines.join('\n') })
    expect(found(n.printed, s), nLines.join('\n')).toEqual(expect.arrayContaining(['receipt', 'query']))
    expect(nLines.some((l) => /\[crit\].*request: "PUT \/api\/v1\/receipts\/<secret>\?auth=<secret> HTTP\/1\.1"/.test(l)), nLines.join('\n')).toBe(true)
    expect(nLines.some((l) => /\[info\].*request: "GET \/api\/v1\/receipts\/<secret>\?auth=<secret> HTTP\/1\.1"/.test(l)), nLines.join('\n')).toBe(true)
    expect(nLines.some((l) => /"GET \/api\/v1\/receipts\/<secret>\?auth=<secret> HTTP\/1\.1" 400 /.test(l)), nLines.join('\n')).toBe(true)

    s = newSecrets()
    const test14Caddy = ['{', '\tlog default {', '\t\tformat filter {', '\t\t\twrap json', '\t\t\tfields {', '\t\t\t\trequest>uri regexp "\\?.*" ""', '\t\t\t}', '\t\t}', '\t}', '}'].join('\n')
    const c = await failEverything(lab, caddyRun(certs, DOWN, test14Caddy), 'down', s)
    const cLines = leakedLines(c.printed, s)
    test.info().annotations.push({ type: 'Caddy as test.14 shipped it', description: cLines.slice(0, 3).join('\n') })
    expect(found(c.printed, s).sort(), cLines.join('\n')).toEqual(['file', 'header', 'receipt'])

    s = newSecrets()
    const t = await failEverything(lab, traefikRun(certs, UPSTREAM, 'accessLog: {}'), 'skirl', s)
    const tLines = leakedLines(t.printed, s)
    test.info().annotations.push({ type: 'Traefik with an access log', description: tLines.slice(0, 3).join('\n') })
    expect(found(t.printed, s), tLines.join('\n')).toEqual(expect.arrayContaining(['receipt', 'file', 'query']))
  })
})

// DEPLOY3 (docs/security/review-2026-11.md): the nginx example had no port-80
// redirect, and no example sent HSTS. Now each shipped configuration answers
// plain HTTP on port 80 with a permanent redirect to the same address on
// HTTPS, writing no ?auth= to its logs on the way (AUTH6), and adds no
// Strict-Transport-Security of its own (Skirl sends it once turned on).
const traefikBoth = ['entryPoints:', '  web:', '    address: ":80"', '  websecure:', '    address: ":443"', 'providers:', '  file:', '    filename: /etc/traefik/dynamic.yml', 'log:', '  level: ERROR', ''].join('\n')
const shipped = {
  nginx: () => ({
    image: IMAGES.nginx,
    files: { 'default.conf': `${nginxRedirect(HOST)}\n${nginxServer(HOST, UPSTREAM, '/certs/cert.pem', '/certs/key.pem')}` },
    mount: '/etc/nginx/conf.d',
    certs,
  }),
  Caddy: () => ({
    image: IMAGES.caddy,
    files: { Caddyfile: caddyFull(HOST).text.replace(SKIRL_ADDRESS, UPSTREAM).replace(`${HOST} {\n`, `${HOST} {\n\ttls /certs/cert.pem /certs/key.pem\n`) },
    mount: '/etc/caddy',
    certs,
  }),
  Traefik: () => ({
    image: IMAGES.traefik,
    files: { 'traefik.yml': traefikBoth, 'dynamic.yml': `${traefikFull(HOST).text.replace(SKIRL_ADDRESS, UPSTREAM)}\n${traefikCert}` },
    mount: '/etc/traefik',
    certs,
  }),
}

/** curl's view of one request: status, where it redirects, its Strict-Transport-Security. */
function curlHead(url: string): { code: string; to: string; sts: string } {
  const port = new URL(url).port
  const r = spawnSync('curl', ['-sk', '-D', '-', '-o', '/dev/null', '-w', '\n%{http_code} %{redirect_url}', '--resolve', `${HOST}:${port}:127.0.0.1`, url], { encoding: 'utf8', timeout: 10_000 })
  const lines = r.stdout.trim().split('\n')
  const [code = '', to = ''] = (lines.at(-1) ?? '').split(' ')
  const sts = lines.find((l) => /^strict-transport-security:/i.test(l))?.split(':')[1]?.trim() ?? ''
  return { code, to, sts }
}

test('DEPLOY3: the shipped nginx, Caddy and Traefik send port 80 to HTTPS, logging no ?auth=', async () => {
  test.setTimeout(180_000)
  const secret = randomBytes(12).toString('hex')
  for (const [name, run] of Object.entries(shipped)) {
    const proxy = await runProxy({ ...run(), http: true })
    try {
      const plain = `http://${HOST}:${PROXY_HTTP_PORT}/alerts?auth=${secret}&x=1`
      let got = curlHead(plain)
      for (let i = 0; i < 50 && got.code === '000'; i++) {
        await new Promise((r) => setTimeout(r, 200))
        got = curlHead(plain)
      }
      test.info().annotations.push({ type: `${name} on port 80`, description: `${got.code} → ${got.to.replace(secret, '<secret>')}` })
      expect(['301', '308'], `${name}: plain HTTP answered ${got.code}`).toContain(got.code)
      expect(got.to, name).toBe(`https://${HOST}/alerts?auth=${secret}&x=1`)
      expect(got.sts, `${name}: HSTS over plain HTTP`).toBe('')
      // Over HTTPS the proxy adds none of its own: HTTPS only is off.
      expect(curlHead(`${ORIGIN}/v1/health`).sts, `${name}: HSTS of the proxy's own`).toBe('')
      await new Promise((r) => setTimeout(r, 500))
      const logs = spawnSync('docker', ['logs', proxy.name], { encoding: 'utf8' })
      expect(`${logs.stdout}${logs.stderr}`.includes(secret), `${name}: the token is in its log`).toBe(false)
    } finally {
      proxy.stop()
    }
  }
})

// DEPLOY3, HTTPS only from the page, behind the shipped nginx, in the
// browser: Skirl's HSTS reaches the browser only once an admin ticked it on
// a page on HTTPS; the browser then refuses plain HTTP at that name on
// every port (here another program on this machine, as a LAN install's
// router page or second service would be), which is why Skirl will not
// send it for a name only a local network knows. Turned off, one visit
// over HTTPS makes the browser forget it.
test('DEPLOY3: HTTPS only, ticked in the page, reaches the browser over HTTPS only and is undone by unticking it', async () => {
  test.setTimeout(180_000)
  await trustDirectly()
  const proxy = await runProxy({ ...shipped.nginx(), http: true })
  const otherPort = Number(process.env.SKIRL_E2E_PROXY_OTHER_PORT ?? 18445)
  const other = createServer((_, res) => res.end('another program on this machine'))
  await new Promise<void>((ok) => other.listen(otherPort, '127.0.0.1', ok))
  const elsewhere = `http://${HOST}:${otherPort}/`
  const ctx = await browser.newContext()
  const problems = await watch(ctx)
  const page = await ctx.newPage()
  /** Skirl's Strict-Transport-Security, read by the page's own fetch (the browser finds notify.test; page.request does not). */
  const sts = () => page.evaluate(async () => (await fetch('/v1/health')).headers.get('strict-transport-security') ?? '')
  /** Whether the other program at this name can be opened over plain HTTP. */
  const reachable = async () => {
    // A tab of its own: a refused navigation leaves its tab on an error page.
    const tab = await ctx.newPage()
    try {
      await tab.goto(elsewhere)
      return (await tab.textContent('body'))?.includes('another program') ?? false
    } catch {
      return false
    } finally {
      await tab.close()
    }
  }
  try {
    expect(await reachable(), 'before').toBe(true)
    await page.goto(`${ORIGIN}/login`)
    await page.getByLabel('Username', { exact: true }).fill(ADMIN.username)
    await page.getByLabel('Password', { exact: true }).fill(ADMIN.password)
    await page.getByRole('button', { name: 'Sign in' }).click()
    await expect(page).toHaveURL(/\/inbox/)
    expect(await sts(), 'before it is ticked').toBe('')
    expect(await reachable(), 'after a visit over HTTPS, before it is ticked').toBe(true)

    await page.goto(`${ORIGIN}/admin/settings/https`)
    await expect(page.getByText('Now: Off.')).toBeVisible()
    await page.getByLabel(`Browsers use only HTTPS for ${HOST}`).check()
    await page.getByRole('button', { name: 'Save' }).click()
    await expect(page.getByText('Saved. Every answer over HTTPS says so from now on.')).toBeVisible()
    await expect(page.getByText(`Now: On for ${HOST}.`)).toBeVisible()
    expect(await sts()).toBe('max-age=31536000')
    expect(curlHead(`http://${HOST}:${PROXY_HTTP_PORT}/v1/health`).sts, 'over plain HTTP').toBe('')
    await page.goto(`${ORIGIN}/inbox`)
    expect(await reachable(), 'another program at this name, on plain HTTP, with HSTS kept').toBe(false)

    await page.goto(`${ORIGIN}/admin/settings/https`)
    await page.getByLabel(`Browsers use only HTTPS for ${HOST}`).uncheck()
    await page.getByRole('button', { name: 'Save' }).click()
    await expect(page.getByText('Saved. Each browser that kept it forgets it at its next visit over HTTPS.')).toBeVisible()
    await expect(page.getByText(new RegExp(`Now: Off; browsers are told to forget it for ${HOST.replace('.', '\\.')} until `))).toBeVisible()
    expect(await sts()).toBe('max-age=0')
    await page.goto(`${ORIGIN}/inbox`)
    expect(await reachable(), 'after one visit over HTTPS once unticked').toBe(true)
  } finally {
    await ctx.close()
    await new Promise<void>((ok) => other.close(() => ok()))
    proxy.stop()
  }
  expect(unexpected(problems), 'console errors, CSP violations or dialogs').toEqual([])
})
