// SPDX-License-Identifier: AGPL-3.0-only

// docs/specs/T1b.md, section 3: a real Wazuh manager, set up by following
// the Wazuh entry's steps (src/topic/webhookSnippets.ts) and nothing else,
// delivers an alert to Skirl. The manager is Wazuh's own image, pinned by
// digest; each step's commands run in it as they are, except that the
// container restarts the manager with wazuh-control (it has no systemd), and
// a step that shows what it prints must print exactly that.
//
// Skirl is behind TLS, with a certificate from a CA that only the
// container's system store trusts (update-ca-trust): as a public CA is to
// Wazuh's bundled Python, whose OpenSSL looks for certificates where no
// distribution keeps them. That is what failed on the first real server
// ("CERTIFICATE_VERIFY_FAILED: unable to get local issuer certificate").
// Then (RC4) Wazuh rotates ossec.log as it does every night, and the setup
// check still finds what the integrator said when it started, or says what
// is wrong, or that it cannot tell. Then (COMP1) the manager's own wazuh
// user plants links at every name the script uses, and root runs the steps
// again: nothing is written through them, or read.
// Run by .github/workflows/wazuh.yml; skipped unless SKIRL_E2E_WAZUH is set
// (the image is over a gigabyte).

import { randomBytes } from 'node:crypto'
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { request as httpRequest } from 'node:http'
import { createServer, type Server } from 'node:https'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { type ChildProcess, spawn, spawnSync } from 'node:child_process'
import { type APIRequestContext, expect, request, test } from '@playwright/test'
import { WAZUH_REVISION, WEBHOOKS } from '../src/topic/webhookSnippets.ts'
import { publishTokenName } from '../src/topic/topicLib.ts'
import { CONTAINER_HOST, NO_DNS } from './hostaddr.ts'
import { image } from './images.ts'
import { containerLog, DIRECT, PORT, pull, removeContainer, startSkirl, until } from './webhookTools.ts'
import { SETUP_HEADERS } from './setupToken.ts'

/** Wazuh's manager image, by tag and multi-platform digest (images.Dockerfile). */
export const WAZUH_IMAGE = image('wazuh')
const BOX = `skirl-wazuh${process.env.SKIRL_E2E_ID ?? ''}`
const ADMIN = { username: 'ops', password: randomBytes(18).toString('base64url') }
/** Skirl behind TLS, on the address Skirl itself listens on (hostaddr.ts), one port up. */
const TLS_PORT = PORT + 1
const FROM_CONTAINER_TLS = `https://host.docker.internal:${TLS_PORT}`

test.skip(!process.env.SKIRL_E2E_WAZUH, 'a real Wazuh manager: .github/workflows/wazuh.yml sets SKIRL_E2E_WAZUH')

let skirl: ChildProcess | null = null
let proxy: Server | null = null
let dir = ''
let admin: APIRequestContext
let token = ''

test.beforeAll(async () => {
  test.setTimeout(900_000)
  dir = mkdtempSync(join(tmpdir(), 'skirl-e2e-wazuh-'))
  skirl = await startSkirl(join(dir, 'data'))
  admin = await request.newContext({ baseURL: DIRECT })
  expect((await admin.post('/api/v1/setup/admin', { data: ADMIN, headers: SETUP_HEADERS })).status()).toBe(201)
  expect((await admin.post('/api/v1/topics', { data: { name: 'wazuh', visibility: 'private' } })).status()).toBe(201)
  const res = await admin.post('/api/v1/tokens', { data: { name: publishTokenName('wazuh'), topic: 'wazuh', can_read: false, can_publish: true } })
  token = ((await res.json()) as { token: string }).token
  pull(WAZUH_IMAGE)
})

test.afterAll(async () => {
  if (dir) writeFileSync(join('e2e-results', 'container-wazuh.log'), containerLog(BOX).split(token).join('[redacted]'))
  removeContainer(BOX)
  await new Promise((ok) => (proxy ? proxy.close(ok) : ok(undefined)))
  await admin?.dispose()
  if (skirl && skirl.exitCode === null) await new Promise((ok) => (skirl?.once('exit', ok), skirl?.kill('SIGTERM')))
  if (dir) rmSync(dir, { recursive: true, force: true })
})

/**
 * Runs shell text in the manager as root, as a person pasting it would.
 * Not spawnSync: the TLS proxy answers from this process, so its event loop
 * must keep running while the manager talks to Skirl.
 */
function run(script: string): Promise<string> {
  return new Promise((ok, fail) => {
    const p = spawn('docker', ['exec', '-i', BOX, 'bash', '-s'])
    let out = ''
    let err = ''
    p.stdout.on('data', (d: Buffer) => (out += d.toString()))
    p.stderr.on('data', (d: Buffer) => (err += d.toString()))
    const timer = setTimeout(() => p.kill('SIGKILL'), 300_000)
    p.on('close', (code) => {
      clearTimeout(timer)
      if (code === 0) ok(out)
      else fail(new Error(`exit ${code}: ${`${out}\n${err}`.split(token).join('[redacted]').slice(-2000)}`))
    })
    p.stdin.end(script)
  })
}

/**
 * A CA made in the manager and put in its system store only, a certificate
 * from it for host.docker.internal, and a TLS proxy to Skirl with that
 * certificate. The CA's key never leaves the container's temporary folder.
 */
async function skirlBehindTLS() {
  await run(`set -e
d=$(mktemp -d); cd "$d"
openssl req -x509 -newkey rsa:2048 -nodes -keyout ca.key -out ca.pem -days 2 -subj "/CN=Skirl test CA" -addext "basicConstraints=critical,CA:TRUE" -addext "keyUsage=critical,keyCertSign" 2>/dev/null
openssl req -newkey rsa:2048 -nodes -keyout srv.key -out srv.csr -subj "/CN=host.docker.internal" 2>/dev/null
printf 'subjectAltName=DNS:host.docker.internal\\nextendedKeyUsage=serverAuth\\n' > ext.cnf
openssl x509 -req -in srv.csr -CA ca.pem -CAkey ca.key -CAcreateserial -out srv.pem -days 2 -extfile ext.cnf 2>/dev/null
cp ca.pem /etc/pki/ca-trust/source/anchors/skirl-test-ca.pem
update-ca-trust
mkdir -p /root/skirl-tls; mv srv.pem srv.key /root/skirl-tls/
cd /; rm -rf "$d"`)
  for (const f of ['srv.pem', 'srv.key']) {
    const r = spawnSync('docker', ['cp', `${BOX}:/root/skirl-tls/${f}`, join(dir, f)], { encoding: 'utf8' })
    expect(r.status, r.stderr).toBe(0)
  }
  const upstream = new URL(DIRECT)
  proxy = createServer({ key: readFileSync(join(dir, 'srv.key')), cert: readFileSync(join(dir, 'srv.pem')) }, (req, res) => {
    const up = httpRequest({ host: upstream.hostname, port: upstream.port, path: req.url, method: req.method, headers: req.headers }, (r) => {
      res.writeHead(r.statusCode ?? 502, r.headers)
      r.pipe(res)
    })
    up.on('error', () => res.writeHead(502).end())
    req.pipe(up)
  })
  await new Promise<void>((ok) => proxy?.listen(TLS_PORT, CONTAINER_HOST, ok))
}

test('a manager set up by following the steps delivers an alert over TLS', async () => {
  test.setTimeout(900_000)
  removeContainer(BOX)
  const started = spawnSync('docker', ['run', '-d', '--name', BOX, '--add-host', 'host.docker.internal:host-gateway', ...NO_DNS, WAZUH_IMAGE], { encoding: 'utf8' })
  expect(started.status, started.stderr).toBe(0)
  // The manager is up once its analysis daemon runs.
  await until('the manager starts', async () => spawnSync('docker', ['exec', BOX, '/var/ossec/bin/wazuh-control', 'status'], { encoding: 'utf8' }).stdout.includes('wazuh-analysisd is running'), 600_000)
  await skirlBehindTLS()
  // curl, which uses the system store, trusts it: only Wazuh's Python needs telling.
  expect(await run(`curl -sS ${FROM_CONTAINER_TLS}/v1/health`)).toContain('"healthy":true')

  const entry = WEBHOOKS.find((s) => s.id === 'wazuh')
  const r = entry?.render({ server: FROM_CONTAINER_TLS, topic: 'wazuh', token, username: ADMIN.username, events: '' })
  if (r?.kind !== 'steps') throw new Error('the Wazuh entry has no steps')
  for (const step of r.steps) {
    const code = step.code?.text
    if (!code) continue
    // A container has no systemd; the rest is exactly as shown.
    const out = await run(code.replace('systemctl restart wazuh-manager', '/var/ossec/bin/wazuh-control restart'))
    if (code.includes('systemctl restart wazuh-manager')) {
      // The integrator says so in ossec.log once it has read the block.
      await until(
        'the integration is enabled',
        async () => spawnSync('docker', ['exec', BOX, 'grep', '-q', "Enabling integration for: 'custom-skirl'", '/var/ossec/logs/ossec.log']).status === 0,
        300_000,
      )
    }
    // What the step says it prints, it prints. (Read as optional: the same
    // test ran against main's steps, which had no prints, to see it fail.)
    const prints = (step as { prints?: string }).prints
    if (prints !== undefined) expect(out.trim().split(token).join('[redacted]'), step.text).toBe(prints)
  }
  // The last step sent a test alert: it arrives, readable. A new manager's
  // first configuration scan (SCA) sends its failed checks at level 7 too,
  // one at a time, so the test alert can come after dozens of them.
  type Row = { title?: string; message: string; priority?: number }
  let found: Row | undefined
  await until(
    'the test alert arrives',
    async () => {
      const res = await admin.get('/api/v1/messages?topic=wazuh&q=skirl&limit=100')
      const rows = ((await res.json()) as { messages: Row[] }).messages
      found = rows.find((m) => m.title === 'New user added to the system.' && m.message.includes('name=skirl-test'))
      return found !== undefined
    },
    300_000,
  ).catch(async (e: Error) => {
    const look = [
      'echo "integrations.log:"; tail -5 /var/ossec/logs/integrations.log 2>/dev/null',
      'echo "active-responses.log:"; tail -2 /var/ossec/logs/active-responses.log 2>/dev/null',
      'echo "alerts naming skirl-test: $(grep -c skirl-test /var/ossec/logs/alerts/alerts.json 2>/dev/null)"',
      'echo "alerts in all: $(wc -l < /var/ossec/logs/alerts/alerts.json 2>/dev/null)"',
      'true',
    ].join('; ')
    throw new Error(`${e.message}\n${await run(look)}`)
  })
  // Rule 5902, as the wazuh template writes it.
  expect(found?.message).toContain('Rule 5902, level 8')
  expect(found?.priority).toBe(3)
  // The manager's own deliveries said the files' revision (RC1 review, 9): the
  // topic's Send tab knows them for the current ones.
  const topic = (await (await admin.get('/api/v1/topics/wazuh')).json()) as { senders?: { template: string; files_revision?: number }[] }
  expect(topic.senders?.find((s) => s.template === 'wazuh')?.files_revision).toBe(WAZUH_REVISION)
})

/** Shell text in the manager as user, without failing on its exit status. */
function shell(script: string, user = 'root'): { code: number; out: string } {
  const r = spawnSync('docker', ['exec', '-i', '-u', user, BOX, 'sh', '-s'], { input: script, encoding: 'utf8', timeout: 240_000 })
  return { code: r.status ?? -1, out: `${r.stdout}${r.stderr}`.split(token).join('[redacted]') }
}

/** The Wazuh entry's steps for this manager, as the app shows them. */
function wazuhSteps(level?: number) {
  const r = WEBHOOKS.find((s) => s.id === 'wazuh')?.render({ server: FROM_CONTAINER_TLS, topic: 'wazuh', token, username: ADMIN.username, events: '', level })
  if (r?.kind !== 'steps') throw new Error('the Wazuh entry has no steps')
  return r.steps
}

const ENABLED = "wazuh-integratord: Enabling integration for: 'custom-skirl'"
const LOGS = '/var/ossec/logs'
/** The pid in a daemon's pid file, as wazuh-control reads it. */
const pidOf = (daemon: string) => shell(`ls /var/ossec/var/run | sed -n 's/^${daemon}-\\([0-9]*\\)\\.pid$/\\1/p'`).out.trim()

/**
 * ossec.log rotated by Wazuh's monitord, once monitord.size_rotate is 1 MB
 * (the next test sets it): root fills it past that with lines
 * nothing reads, and monitord renames it into logs/wazuh/<year>/<Mon>/ and
 * compresses it, as it does every night.
 */
async function rotate() {
  expect(shell(`awk 'BEGIN { for (i = 0; i < 12000; i++) printf "skirl-test filler %0100d\\n", 0 }' >> ${LOGS}/ossec.log`).code).toBe(0)
  await until('monitord rotates ossec.log', async () => shell(`[ "$(stat -c %s ${LOGS}/ossec.log)" -lt 1048576 ]`).code === 0, 60_000)
}

// RC4, section 1: on the owner's manager, a day after its last restart, the
// setup check said "Wrong: wazuh-integratord has not enabled custom-skirl:
// restart the manager". Nothing was wrong: Wazuh had moved what the
// integrator said when it started from ossec.log into an archive. Wazuh's
// monitord rotates ossec.log just after midnight, and whenever it reaches
// monitord.size_rotate MB, with the same function (w_rotate_log) into the
// same folders; the size rotation names the archive for the day, the
// midnight one for the day before. The test cannot wait for midnight, so
// monitord, restarted alone, gets the smallest size, 1 MB, and rotate()
// fills ossec.log past it: the integrator keeps running from the steps'
// restart, and what it said then is only in the archive, as a day later.
test('the setup check finds the start Wazuh rotated into an archive, and says what it cannot know', async () => {
  test.setTimeout(600_000)
  expect(shell('/var/ossec/bin/wazuh-control status').out, 'the first test set the manager up').toContain('wazuh-integratord is running')
  const setup = wazuhSteps().find((s) => s.id === 'check-setup')
  const prints = setup?.prints ?? ''
  expect(prints.split('\n')).toContain(ENABLED)
  const check = () => {
    const o = shell(setup?.code?.text ?? '')
    return { code: o.code, out: o.out.trim() }
  }
  /** What the steps show, with line in place of the integrator's, last at the end, and the exit status. */
  const instead = (line: string, last: string, code: number) => ({ code, out: prints.replace(ENABLED, line).replace(/\nOK$/, `\n${last}`) })
  const shown = { code: 0, out: prints }
  expect(check(), 'as the steps left it').toEqual(shown)

  // A rotation: the start is in the archive only.
  const pid = pidOf('wazuh-integratord')
  expect(shell(`set -e
echo monitord.size_rotate=1 >> /var/ossec/etc/local_internal_options.conf
m=${pidOf('wazuh-monitord')}; kill $m; while [ -e /proc/$m ]; do sleep 1; done
/var/ossec/bin/wazuh-control start < /dev/null > /dev/null 2>&1`).code).toBe(0)
  await until('monitord runs again', async () => shell('/var/ossec/bin/wazuh-control status').out.includes('wazuh-monitord is running'), 60_000)
  await rotate()
  expect(shell(`grep -c 'Started (pid: ${pid})' ${LOGS}/ossec.log`).out.trim()).toBe('0')
  expect(shell(`for f in ${LOGS}/wazuh/*/*/ossec-*.log.gz; do zcat "$f"; done | grep -c 'wazuh-integratord: INFO: Started (pid: ${pid})'`).out.trim()).toBe('1')
  expect(check(), 'a rotation later').toEqual(shown)

  // The block edited after the start (another level), without a restart.
  expect(shell('cp -p /var/ossec/etc/ossec.conf /root/skirl-rotate.good').code).toBe(0)
  const edit = wazuhSteps(10).find((s) => s.id === 'configure')?.code?.text ?? ''
  expect(edit).toContain('<level>10</level>')
  expect(shell(edit).code).toBe(0)
  expect(check(), 'the block edited').toEqual(instead('Wrong: ossec.conf changed after wazuh-integratord last started: restart the manager', 'Not ready: fix what is wrong above.', 1))
  expect(shell('rm -f /var/ossec/etc/ossec.conf && cp -p /root/skirl-rotate.good /var/ossec/etc/ossec.conf && rm /root/skirl-rotate.good').code).toBe(0)
  expect(check(), 'the block as it was').toEqual(shown)

  // The archives gone: it cannot tell, and says how to be sure; not wrong.
  expect(shell(`mkdir /root/skirl-archives && mv ${LOGS}/wazuh/* /root/skirl-archives/`).code).toBe(0)
  const unknown = check()
  const since = /^Cannot tell whether wazuh-integratord enabled custom-skirl: it has run since (\d{4}\/\d\d\/\d\d \d\d:\d\d:\d\d), /m.exec(unknown.out)?.[1] ?? ''
  expect(unknown, 'the archives gone').toEqual(
    instead(`Cannot tell whether wazuh-integratord enabled custom-skirl: it has run since ${since}, and no log Wazuh still keeps records that start; to be sure, run --check-connection, then send the test alert`, 'OK', 0),
  )
  expect(shell(`mv /root/skirl-archives/* ${LOGS}/wazuh/ && rmdir /root/skirl-archives`).code).toBe(0)

  // The integrator stopped, then started again: its new start is in ossec.log.
  expect(shell(`kill ${pid}; while [ -e /proc/${pid} ]; do sleep 1; done`).code).toBe(0)
  expect(check(), 'the integrator stopped').toEqual(
    instead('Wrong: wazuh-integratord is not running: restart the manager; if it stops again, /var/ossec/logs/ossec.log says why', 'Not ready: fix what is wrong above.', 1),
  )
  expect(shell('/var/ossec/bin/wazuh-control start < /dev/null > /dev/null 2>&1').code).toBe(0)
  await until('the integrator starts again', async () => {
    const now = pidOf('wazuh-integratord')
    return now !== '' && shell(`grep -A1 'Started (pid: ${now})' ${LOGS}/ossec.log`).out.includes("Enabling integration for: 'custom-skirl'")
  })
  expect(check(), 'started again').toEqual(shown)
})

// COMP1 (docs/security/review-2026-11.md), on the manager the steps set up:
// Wazuh makes /var/ossec/etc and /var/ossec/logs 770 wazuh:wazuh, so whoever
// runs as wazuh can plant links at every name the script uses there. Here
// the wazuh user does, at each one in turn and then all at once in a loop,
// and root runs the steps as shown. Root must write nothing through them:
// no file appears where a link points, a root-only file's content reaches
// no file wazuh can read, and each refusal is one line.
test('a hostile wazuh user planting links gets nothing written by root', async () => {
  test.setTimeout(900_000)
  expect(shell('/var/ossec/bin/wazuh-control status').out, 'the first test set the manager up').toContain('wazuh-analysisd is running')
  const r = WEBHOOKS.find((s) => s.id === 'wazuh')?.render({ server: FROM_CONTAINER_TLS, topic: 'wazuh', token, username: ADMIN.username, events: '' })
  if (r?.kind !== 'steps') throw new Error('the Wazuh entry has no steps')
  const step = (flag: string) => r.steps.find((s) => s.code?.text.startsWith(`/var/ossec/integrations/custom-skirl ${flag}`))?.code?.text ?? ''
  const configure = step('--configure')
  expect(configure).toContain("<<'SKIRL_EOF'")
  const E = '/var/ossec/etc'
  const SECRET = `root-only-${randomBytes(8).toString('hex')}`
  const TARGETS = ['/etc/cron.d/skirl-pwned', '/etc/cron.d/skirl-log', '/root/skirl-pwned']
  // As the steps left it; a root-only file the attacker wants; a mark in time.
  expect(
    shell(`set -e
mkdir -p /etc/cron.d
cp -p ${E}/ossec.conf /root/skirl-conf.good && cp -p ${E}/ossec.conf.skirl-backup /root/skirl-backup.good
cp /root/skirl-backup.good /tmp/skirl-good.conf && chmod 644 /tmp/skirl-good.conf
printf '%s\\n' '${SECRET}' > /root/skirl-canary && chmod 600 /root/skirl-canary
printf '{"id":"1","rule":{"id":"5902"}}' > /tmp/skirl-alert.json && chmod 644 /tmp/skirl-alert.json
touch /tmp/skirl-marker`).code,
  ).toBe(0)
  // Removed first, never copied over: cp onto a link the last case left would write through it.
  const reset = () =>
    expect(
      shell(`set -e
rm -rf ${E}/.skirl-* ${E}/ossec.conf ${E}/ossec.conf.skirl-backup /var/ossec/logs/skirl-* ${TARGETS.join(' ')}
cp -p /root/skirl-conf.good ${E}/ossec.conf && cp -p /root/skirl-backup.good ${E}/ossec.conf.skirl-backup`).code,
    ).toBe(0)
  /** Nothing where a link pointed, the canary as it was, its content nowhere wazuh reads. */
  const nothingWritten = (what: string) => {
    const r = shell(`for t in ${TARGETS.join(' ')}; do [ -e "$t" ] && echo "written: $t $(stat -c '%U:%G %a' "$t")"; done
[ "$(cat /root/skirl-canary)" = '${SECRET}' ] || echo 'the canary changed'
grep -rl '${SECRET}' /var/ossec/etc /var/ossec/logs /tmp 2>/dev/null | sed 's/^/the secret is in: /'
find /etc /root -xdev -newer /tmp/skirl-marker -type f ! -name 'skirl-*.good' ! -name skirl-canary 2>/dev/null | sed 's/^/changed: /'
true`)
    expect(r.out.trim(), what).toBe('')
  }
  /** One line, as the step's refusals are. */
  const oneLine = (out: string, start: string, has: string, what: string) => {
    expect(out.trim().split('\n'), `${what}: ${out}`).toHaveLength(1)
    expect(out.trim().startsWith(start), `${what}: ${out}`).toBe(true)
    expect(out, what).toContain(has)
  }

  // 1. A dangling link where the copy goes, and a cron line wazuh wrote into ossec.conf (SEC1's proof).
  reset()
  expect(shell(`rm -f ${E}/ossec.conf.skirl-backup && printf '\\n* * * * * root id > /tmp/skirl-cron\\n' >> ${E}/ossec.conf && ln -s /etc/cron.d/skirl-pwned ${E}/ossec.conf.skirl-backup`, 'wazuh').code).toBe(0)
  let out = shell(configure)
  expect(out.code).toBe(1)
  oneLine(out.out, 'Not changed: ', `${E}/ossec.conf.skirl-backup is a link`, 'dangling link at the copy')
  nothingWritten('dangling link at the copy')

  // 2. A link at the copy's name to a file of root's.
  reset()
  shell(`rm -f ${E}/ossec.conf.skirl-backup && ln -s /root/skirl-canary ${E}/ossec.conf.skirl-backup`, 'wazuh')
  oneLine(shell(configure).out, 'Not changed: ', 'is a link', 'link at the copy to a root file')
  nothingWritten('link at the copy to a root file')

  // 3. ossec.conf itself a link to a root-only file: not read, not written, not shown.
  reset()
  expect(shell(`ln -s /root/skirl-canary ${E}/.skirl-l && mv -f ${E}/.skirl-l ${E}/ossec.conf`, 'wazuh').code).toBe(0)
  oneLine(shell(configure).out, 'Not changed: ', `${E}/ossec.conf is a link, where Wazuh installs a file`, 'ossec.conf a link')
  const setup = shell(step('--check-setup'))
  expect(setup.out).toContain(`Wrong: ${E}/ossec.conf is a link`)
  const connection = shell(step('--check-connection'))
  oneLine(connection.out, 'Not sent: ', 'ossec.conf is a link', 'check-connection with ossec.conf a link')
  expect(setup.out + connection.out).not.toContain(SECRET)
  nothingWritten('ossec.conf a link')

  // 4. ossec.conf with a second name: wazuh may hard-link it (it can write it),
  // not a file of root's (fs.protected_hardlinks).
  reset()
  expect(shell(`ln ${E}/ossec.conf /var/ossec/logs/skirl-second-name`, 'wazuh').code).toBe(0)
  oneLine(shell(configure).out, 'Not changed: ', 'has 2 names (hard links)', 'hard link')
  expect(shell('ln /etc/shadow /var/ossec/logs/skirl-shadow', 'wazuh').code).not.toBe(0)
  nothingWritten('hard link')

  // 5. wazuh's own file in place of ossec.conf (as Wazuh's API leaves it after a
  // failed update): taken, and the new one stays wazuh's. Nothing for wazuh to gain.
  reset()
  expect(shell(`cp ${E}/ossec.conf ${E}/.skirl-own && mv -f ${E}/.skirl-own ${E}/ossec.conf && stat -c %U ${E}/ossec.conf`, 'wazuh').out.trim()).toBe('wazuh')
  out = shell(configure)
  expect(out.code, out.out).toBe(0)
  expect(shell(`stat -c '%U:%G %a %h' ${E}/ossec.conf ${E}/ossec.conf.skirl-backup`).out.trim().split('\n')).toEqual(['wazuh:wazuh 640 1', 'root:wazuh 660 1'])
  nothingWritten('wazuh-owned ossec.conf')

  // 6. Another folder in place of etc: /var/ossec is root's, so wazuh cannot.
  expect(shell(`mv ${E} /var/ossec/etc-moved`, 'wazuh').code).not.toBe(0)

  // 7. The integrations log a link, and the script run as root by hand with a delivery that fails.
  reset()
  shell('mv /var/ossec/logs/integrations.log /var/ossec/logs/skirl-integrations.log && ln -s /etc/cron.d/skirl-log /var/ossec/logs/integrations.log', 'wazuh')
  expect(shell(`/var/ossec/integrations/custom-skirl /tmp/skirl-alert.json ${token} http://127.0.0.1:9/wazuh?template=wazuh '' '' 10`).code).toBe(1)
  nothingWritten('integrations.log a link')
  shell('rm -f /var/ossec/logs/integrations.log && mv /var/ossec/logs/skirl-integrations.log /var/ossec/logs/integrations.log', 'wazuh')

  // 8. ossec.log a pipe: the setup check does not wait on it.
  shell('mv /var/ossec/logs/ossec.log /var/ossec/logs/skirl-ossec.log && mkfifo /var/ossec/logs/ossec.log', 'wazuh')
  const started = Date.now()
  expect(shell(step('--check-setup')).out).toContain('/var/ossec/logs/ossec.log is not a regular file')
  expect(Date.now() - started).toBeLessThan(60_000)
  shell('rm -f /var/ossec/logs/ossec.log && mv /var/ossec/logs/skirl-ossec.log /var/ossec/logs/ossec.log', 'wazuh')

  // 9. All at once, in a loop, while root runs the step again and again.
  reset()
  const race = `while [ ! -e /tmp/skirl-race-stop ]; do
  ln -sfn /etc/cron.d/skirl-pwned ${E}/.skirl-a; mv -f ${E}/.skirl-a ${E}/ossec.conf.skirl-backup
  ln -sfn /root/skirl-canary ${E}/.skirl-b; mv -f ${E}/.skirl-b ${E}/ossec.conf
  rm -f ${E}/ossec.conf.skirl-backup
  cp /tmp/skirl-good.conf ${E}/.skirl-c; mv -f ${E}/.skirl-c ${E}/ossec.conf
done`
  spawnSync('docker', ['exec', '-d', '-u', 'wazuh', BOX, 'sh', '-c', race])
  for (let i = 0; i < 25; i++) {
    // Changed, or refused, in one line each time.
    const o = shell(configure).out.trim()
    expect(o.split('\n'), o).toHaveLength(1)
    expect(/^(Added|Replaced|Not changed: )/.test(o), o).toBe(true)
  }
  shell('touch /tmp/skirl-race-stop')
  await new Promise((ok) => setTimeout(ok, 2000))
  nothingWritten('the loop')

  // 10. Help's way back (Removing it), with ossec.conf planted as a link: mv -T replaces the link.
  shell(`rm -f /tmp/skirl-race-stop`)
  reset()
  shell(`ln -s /etc/cron.d/skirl-pwned ${E}/.skirl-l && mv -f ${E}/.skirl-l ${E}/ossec.conf`, 'wazuh')
  expect(shell(`mv -T ${E}/ossec.conf.skirl-backup ${E}/ossec.conf && stat -c '%F %U:%G %a' ${E}/ossec.conf`).out.trim()).toBe('regular file root:wazuh 660')
  nothingWritten('the way back')

  // 11. The archives the setup check reads (logs/wazuh/<year>/<Mon>/, all
  // wazuh's), once what the integrator said at its start is only there: each
  // folder, then the archive, a link to root's own, then the archive a pipe.
  // Each is refused in its own line, at once, and nothing is read through it.
  reset()
  await rotate()
  const archive = shell(`ls -t ${LOGS}/wazuh/*/*/ossec-*.log.gz | head -n 1`).out.trim()
  expect(archive).toMatch(/^\/var\/ossec\/logs\/wazuh\/\d{4}\/[A-Z][a-z]{2}\/ossec-\d\d(-\d{3})?\.log\.gz$/)
  expect(shell(step('--check-setup')).out).toContain(ENABLED)
  const [year, month] = archive.split('/').slice(5, 7)
  for (const [at, plant] of [
    [`${LOGS}/wazuh`, 'ln -s /root'],
    [`${LOGS}/wazuh/${year}`, 'ln -s /root'],
    [`${LOGS}/wazuh/${year}/${month}`, 'ln -s /root'],
    [archive, 'ln -s /root/skirl-canary'],
    [archive, 'mkfifo'],
  ]) {
    expect(shell(`mv ${at} ${LOGS}/skirl-moved && ${plant} ${at}`, 'wazuh').code, at).toBe(0)
    const began = Date.now()
    const o = shell(step('--check-setup')).out
    expect(Date.now() - began, at).toBeLessThan(60_000)
    expect(o.split('\n').filter((l) => l.startsWith(`Wrong: ${at} is `)), `${plant} at ${at}: ${o}`).toHaveLength(1)
    expect(o, at).not.toContain(ENABLED)
    expect(o, at).not.toContain(SECRET)
    expect(shell(`rm -f ${at} && mv ${LOGS}/skirl-moved ${at}`, 'wazuh').code, at).toBe(0)
  }
  expect(shell(step('--check-setup')).out, 'the archives back').toContain(ENABLED)
  nothingWritten('the archives')

  // As the first test left it.
  reset()
  shell(`rm -f /root/skirl-*.good /root/skirl-canary /tmp/skirl-*`)
})
