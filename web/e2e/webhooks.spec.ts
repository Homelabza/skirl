// SPDX-License-Identifier: AGPL-3.0-only

// The webhook entries of "Send to this topic", run for real
// (docs/specs/M6c.md, section 5). Each entry's values are read from the
// app's own table (src/topic/webhookSnippets.ts) and given to the tool as
// they are:
//
// - Grafana, Alertmanager (webhook, Slack and Discord receivers) and Gitea:
//   real containers, pinned by digest (e2e/webhookTools.ts), configured with
//   the snippet's values, made to send by doing what a user does.
// - GitHub and GitLab: REPLAYS. Neither can be driven from CI, so their
//   requests (headers and bodies, internal/tmpl/testdata/recorded) are sent
//   to the snippet's URL with the snippet's headers; what each must turn
//   into is internal/tmpl/testdata/builtin_cases.json's row for it.
//
// Tokens never reach the test output or the saved logs, and Skirl's own log
// must not hold one (the ?auth= in a URL included).
import { randomBytes } from 'node:crypto'
import { chmodSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, realpathSync, rmSync, symlinkSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { type ChildProcess, spawnSync } from 'node:child_process'
import { type APIRequestContext, expect, request, test } from '@playwright/test'
import type { Field, Rendered } from '../src/topic/snippets.ts'
import { authParam, wazuhPlainWarning, WEBHOOKS, type WebhookId, type WebhookParams, type WebhookSnippet } from '../src/topic/webhookSnippets.ts'
import { publishTokenName } from '../src/topic/topicLib.ts'
import { containerLog, DIRECT, dockerAvailable, dockerExec, FROM_CONTAINER, IMAGES, pull, recorded, removeContainer, runContainer, startSkirl, until } from './webhookTools.ts'
import { grafanaRunner } from './webhookGrafana.ts'
import { runsIn } from './senderRuns.ts'
import { SETUP_HEADERS } from './setupToken.ts'

const ADMIN = { username: 'ops', password: randomBytes(18).toString('base64url') }
const TOPICS = ['grafana', 'alertmanager', 'am-slack', 'am-discord', 'wazuh', 'docker', 'gitea', 'github', 'github-ci', 'gitlab', 'webhook'] as const
type TopicName = (typeof TOPICS)[number]

test.skip(!process.env.SKIRL_E2E_WEBHOOKS && !dockerAvailable(), 'needs Docker (CI sets SKIRL_E2E_WEBHOOKS, so there a missing Docker fails)')
// In order, one worker; a tool that fails does not stop the others from running.
test.describe.configure({ mode: 'default' })

let skirl: ChildProcess | null = null
let dir = ''
let admin: APIRequestContext
const tokens = {} as Record<TopicName, string>
let secrets: string[] = []
const containers: string[] = []

/** Text with every secret of the run taken out. */
const redact = (s: string) => secrets.reduce((out, x) => (x ? out.split(x).join('[redacted]') : out), s)

test.beforeAll(async () => {
  test.setTimeout(60_000)
  dir = mkdtempSync(join(tmpdir(), 'skirl-e2e-hooks-'))
  skirl = await startSkirl(join(dir, 'data'))
  admin = await request.newContext({ baseURL: DIRECT })
  expect((await admin.post('/api/v1/setup/admin', { data: ADMIN, headers: SETUP_HEADERS })).status()).toBe(201)
  for (const t of TOPICS) {
    expect((await admin.post('/api/v1/topics', { data: { name: t, visibility: 'private' } })).status()).toBe(201)
    // What "New token" on the page does (src/topic/SendTab.tsx).
    const res = await admin.post('/api/v1/tokens', { data: { name: publishTokenName(t), topic: t, can_read: false, can_publish: true } })
    expect(res.status()).toBe(201)
    tokens[t] = ((await res.json()) as { token: string }).token
  }
  secrets = [ADMIN.password, ...Object.values(tokens), ...Object.values(tokens).map(authParam)]
})

test.afterAll(async () => {
  for (const c of containers) {
    writeFileSync(`e2e-results/container-${c}.log`, redact(containerLog(c)))
    removeContainer(c)
  }
  await admin?.dispose()
  // A retry's Skirl takes the same port: wait for this one to be gone.
  if (skirl && skirl.exitCode === null) await new Promise((ok) => (skirl?.once('exit', ok), skirl?.kill('SIGTERM')))
  if (dir) rmSync(dir, { recursive: true, force: true })
})

/** The topics whose steps were rendered with the template's default events. */
const withDefaults = new Set<TopicName>()
const params = (topic: TopicName, server: string, events = ''): WebhookParams => {
  if (!events) withDefaults.add(topic)
  return { server, topic, token: tokens[topic], username: ADMIN.username, events }
}
const entry = (id: WebhookId): WebhookSnippet => WEBHOOKS.find((s) => s.id === id) as WebhookSnippet

/** The labelled values of a form or of steps. */
function fieldsOf(r: Rendered): Record<string, string> {
  const fields: Field[] = r.kind === 'fields' ? r.fields : r.kind === 'steps' ? r.steps.flatMap((s) => s.fields ?? []) : []
  return Object.fromEntries(fields.map((f) => [f.label, f.value]))
}

type Row = { id: string; title?: string; message?: string; priority?: number; tags?: string[]; sequence_id: string; updates?: number; group?: { count: number } }

/** The topic's inbox rows, newest first: one per sequence. */
async function rows(topic: string): Promise<Row[]> {
  const res = await admin.get(`/api/v1/messages?topic=${topic}`)
  expect(res.status()).toBe(200)
  return ((await res.json()) as { messages: Row[] }).messages
}

/** Waits until the topic's rows satisfy ok. */
async function rowsUntil(topic: string, what: string, ok: (r: Row[]) => boolean, ms = 60_000): Promise<Row[]> {
  let last: Row[] = []
  await until(`${topic}: ${what}`, async () => ok((last = await rows(topic))), ms).catch((e: Error) => {
    throw new Error(`${e.message}; rows: ${JSON.stringify(last.map((r) => r.title))}`)
  })
  return last
}

const titles = (r: Row[]) => r.map((x) => x.title)

/** Each message's title: a row of repeats stands for its group's count of them (docs/specs/RC7.md). */
const everyTitle = (r: Row[]) => r.flatMap((x) => Array<string | undefined>(x.group?.count ?? 1).fill(x.title))

/** One of builtin_cases.json's rows for a recorded request. */
type Case = { name: string; request?: string; want: { dropped?: boolean; title?: string } }
const CASES = JSON.parse(readFileSync('../internal/tmpl/testdata/builtin_cases.json', 'utf8')) as Case[]
const wantFor = (tool: string, name: string) => {
  const c = CASES.find((x) => x.request === `recorded/${tool}/${name}.json`)
  if (!c) throw new Error(`builtin_cases.json has no row for recorded/${tool}/${name}.json`)
  return c.want
}

/** Sends a recorded request to url as the tool would; the reply must be a success. */
async function replay(url: string, headers: Record<string, string>, body: unknown) {
  const res = await fetch(url, { method: 'POST', headers: { ...headers, 'Content-Type': 'application/json' }, body: JSON.stringify(body) })
  if (!res.ok) throw new Error(redact(`replay answered ${res.status}: ${await res.text()}`))
}

/** Replays every recorded request of a tool and checks what each left in the inbox. */
async function replayAll(tool: 'github' | 'gitlab', topic: TopicName, url: string, headers: Record<string, string>) {
  for (const r of recorded(tool)) {
    const want = wantFor(tool, r.name)
    const before = await rows(topic)
    await replay(url, { ...r.headers, ...headers }, r.body)
    const after = await rows(topic)
    if (want.dropped) {
      expect(after.map((x) => `${x.id}:${x.updates ?? 0}`), `${r.name} stores nothing`).toEqual(before.map((x) => `${x.id}:${x.updates ?? 0}`))
    } else {
      expect(after[0]?.title, `${r.name} arrives`).toBe(want.title)
    }
  }
}

// --- Alertmanager: one container, the webhook, Slack and Discord receivers
// of the three snippets.

const AM = `skirl-e2e-alertmanager${process.env.SKIRL_E2E_ID ?? ''}`
let amStarted = false

function alertmanager() {
  if (amStarted) return
  const hook = entry('alertmanager').render(params('alertmanager', FROM_CONTAINER))
  const slack = fieldsOf(entry('slack').render(params('am-slack', FROM_CONTAINER)))['Webhook URL']
  const discord = fieldsOf(entry('discord').render(params('am-discord', FROM_CONTAINER)))['Webhook URL']
  expect(hook.kind).toBe('code')
  const config = [
    `route:`,
    `  receiver: skirl`,
    `  group_by: ['alertname', 'via']`,
    `  group_wait: 1s`,
    `  group_interval: 2s`,
    `  repeat_interval: 1h`,
    `  routes:`,
    `    - matchers: ['via="slack"']`,
    `      receiver: skirl-slack`,
    `    - matchers: ['via="discord"']`,
    `      receiver: skirl-discord`,
    hook.kind === 'code' ? hook.text : '',
    `  - name: skirl-slack`,
    `    slack_configs:`,
    `      - api_url: '${slack}'`,
    `        channel: '#alerts'`,
    `        send_resolved: true`,
    `  - name: skirl-discord`,
    `    discord_configs:`,
    `      - webhook_url: '${discord}'`,
    `        send_resolved: true`,
    ``,
  ].join('\n')
  // Its own directory, readable by the container's user (nobody).
  const cfg = mkdtempSync(join(tmpdir(), 'skirl-e2e-am-'))
  chmodSync(cfg, 0o755)
  writeFileSync(join(cfg, 'alertmanager.yml'), config, { mode: 0o644 })
  pull(IMAGES.alertmanager)
  runContainer(AM, ['-v', `${join(cfg, 'alertmanager.yml')}:/etc/alertmanager/alertmanager.yml:ro`], IMAGES.alertmanager, [
    '--config.file=/etc/alertmanager/alertmanager.yml',
    '--cluster.listen-address=',
    '--web.external-url=http://alertmanager.example:9093',
  ])
  containers.push(AM)
  amStarted = true
}

const iso = (offsetS: number) => new Date(Date.now() + offsetS * 1000).toISOString().replace(/\.\d+Z$/, 'Z')
const amStart = iso(-30)

/** amtool alert add, as an alert rule would fire (end ahead) or resolve (end past). */
function amAlert(via: string, firing: boolean) {
  dockerExec(AM, [
    'amtool', '--alertmanager.url=http://localhost:9093', 'alert', 'add',
    'alertname=DiskAlmostFull', 'severity=critical', 'instance=nas01:9100', 'job=node', `via=${via}`,
    '--annotation=summary="Volume 2 is at 91%"',
    '--annotation=description="/volume2 on nas01 has 412 GB free of 4.6 TB."',
    '--generator-url=http://prometheus.example:9090/graph?g0.expr=node_filesystem_avail_bytes',
    `--start=${amStart}`, `--end=${iso(firing ? 1800 : -1)}`,
  ])
}

async function amReady() {
  alertmanager()
  await until('Alertmanager', async () => (dockerExec(AM, ['wget', '-qO-', 'http://localhost:9093/-/ready']), true))
}

/** Alertmanager's own count of failed deliveries for an integration. */
function amFailures(integration: string): number {
  const metrics = dockerExec(AM, ['wget', '-qO-', 'http://localhost:9093/metrics'])
  return metrics
    .split('\n')
    .filter((l) => l.startsWith('alertmanager_notifications_failed_total{') && l.includes(`integration="${integration}"`))
    .reduce((n, l) => n + Number(l.split(' ').pop()), 0)
}

async function amReceiver(via: 'slack' | 'discord', topic: TopicName) {
  await amReady()
  amAlert(via, true)
  await rowsUntil(topic, 'the firing alert', (r) => r.length === 1 && (r[0].title ?? '').startsWith('[FIRING:1] DiskAlmostFull'))
  amAlert(via, false)
  const r = await rowsUntil(topic, 'the resolved alert', (x) => (x[0]?.title ?? '').startsWith('[RESOLVED] DiskAlmostFull'))
  expect(r[0].message, 'readable').not.toMatch(/^\s*$|triggered/)
  expect(amFailures(via), `Alertmanager's failed ${via} deliveries`).toBe(0)
  expect(containerLog(AM)).not.toContain('Notify failed')
}

// --- Gitea.

const GITEA = `skirl-e2e-gitea${process.env.SKIRL_E2E_ID ?? ''}`
const GITEA_PORT = Number(process.env.SKIRL_E2E_GITEA_PORT ?? 18541)
const GITEA_EVENTS: Record<string, string> = {
  Push: 'push',
  'Pull Request': 'pull_request',
  Issues: 'issues',
  'Issue Comment': 'issue_comment',
  'Pull Request Comment': 'pull_request_comment',
  Release: 'release',
}

async function giteaRun(s: WebhookSnippet) {
  const f = fieldsOf(s.render(params('gitea', FROM_CONTAINER)))
  const pass = randomBytes(18).toString('base64url')
  secrets.push(pass)
  pull(IMAGES.gitea)
  runContainer(GITEA, ['-p', `127.0.0.1:${GITEA_PORT}:3000`,
    '-e', 'GITEA__security__INSTALL_LOCK=true', '-e', 'GITEA__database__DB_TYPE=sqlite3',
    '-e', `GITEA__server__ROOT_URL=http://localhost:${GITEA_PORT}/`, '-e', 'GITEA__server__DOMAIN=localhost',
    // Gitea delivers only to public addresses unless told; Skirl is on the Docker host.
    '-e', 'GITEA__security__ALLOWED_HOST_LIST=host.docker.internal,private', '-e', 'GITEA__service__DISABLE_REGISTRATION=true',
    // Its own look for a newer Gitea stays off: nothing outside (RC1 review, item 12; NO_DNS stops it too).
    '-e', 'GITEA__cron.update_checker__ENABLED=false'], IMAGES.gitea)
  containers.push(GITEA)
  const G = `http://127.0.0.1:${GITEA_PORT}/api/v1`
  await until('Gitea', async () => (await fetch(`${G}/version`)).ok)
  dockerExec(GITEA, ['gitea', 'admin', 'user', 'create', '--admin', '--username', 'ops', '--password', pass, '--email', 'ops@example.invalid', '--must-change-password=false'], 'git')
  const basic = `Basic ${Buffer.from(`ops:${pass}`).toString('base64')}`
  const api = async (path: string, body: unknown, method = 'POST', auth = basic) => {
    const res = await fetch(`${G}${path}`, { method, headers: { Authorization: auth, 'Content-Type': 'application/json' }, body: JSON.stringify(body) })
    const text = await res.text()
    if (!res.ok) throw new Error(redact(`Gitea ${method} ${path}: ${res.status} ${text}`))
    return (text ? JSON.parse(text) : {}) as Record<string, unknown>
  }
  await api('/user/repos', { name: 'infra', auto_init: true, default_branch: 'main' })
  // The form's values, as the form sends them (the Target URL, the method
  // and content type in lower case, the chosen events, the header).
  const events = f.Events.split(', ').map((e) => GITEA_EVENTS[e] ?? e)
  await api('/repos/ops/infra/hooks', {
    type: 'gitea',
    config: { url: f['Target URL'], http_method: f['HTTP Method'].toLowerCase(), content_type: f['POST Content Type'] === 'application/json' ? 'json' : 'form' },
    events,
    authorization_header: f['Authorization Header'],
    active: true,
  })
  const file = async (path: string, message: string, branch: string) =>
    api(`/repos/ops/infra/contents/${path}`, { content: Buffer.from(`${message}\n`).toString('base64'), message, branch })
  await file('backup.txt', 'Rotate the backup key', 'main')
  await rowsUntil('gitea', 'the push', (r) => titles(r).includes('ops pushed 1 commit to main · ops/infra'))
  await api('/repos/ops/infra/branches', { new_branch_name: 'nas02', old_branch_name: 'main' })
  await file('hosts/nas02.ini', 'Add nas02', 'nas02')
  const pr = (await api('/repos/ops/infra/pulls', { head: 'nas02', base: 'main', title: 'Add nas02' })).number as number
  await rowsUntil('gitea', 'the pull request', (r) => titles(r).includes(`PR #${pr} opened: Add nas02 · ops/infra`))
  await api(`/repos/ops/infra/pulls/${pr}/merge`, { Do: 'merge' })
  await rowsUntil('gitea', 'the merge', (r) => titles(r).includes(`PR #${pr} merged: Add nas02 · ops/infra`))
}

// --- How each entry is run; the table's every entry must have one.

const RUNNERS: Record<WebhookId, (s: WebhookSnippet) => Promise<void>> = {
  grafana: (s) => grafanaRunner(s, { params: params('grafana', FROM_CONTAINER), containers, secrets, rowsUntil, fieldsOf }),
  alertmanager: async () => {
    await amReady()
    amAlert('webhook', true)
    const fired = await rowsUntil('alertmanager', 'the firing alert', (r) => r.length === 1 && r[0].title === 'DiskAlmostFull · nas01:9100')
    expect(fired[0].priority).toBe(5)
    amAlert('webhook', false)
    // The resolved alert replaces the one it fired with: one row, updated once.
    const r = await rowsUntil('alertmanager', 'the resolved alert', (x) => x[0]?.title === 'Resolved: DiskAlmostFull · nas01:9100')
    expect(r.length).toBe(1)
    expect(r[0].updates).toBe(1)
    expect(r[0].sequence_id).toBe(fired[0].sequence_id)
    expect(amFailures('webhook')).toBe(0)
  },
  slack: () => amReceiver('slack', 'am-slack'),
  discord: () => amReceiver('discord', 'am-discord'),
  gitea: giteaRun,
  // A replay (see the file's comment): GitHub cannot be driven from CI.
  github: async (s) => {
    const url = fieldsOf(s.render(params('github', DIRECT)))['Payload URL']
    await replayAll('github', 'github', url, {})
    // CI failed, then passed on the same branch: one row, saying passed.
    const ci = (await rows('github')).filter((r) => /(failed|passed) on master/.test(r.title ?? ''))
    expect(titles(ci)).toEqual(['test passed on master · octo-org/octo-repo'])
    // The sender chose only failures: the pass is dropped, the failure stays.
    const only = fieldsOf(s.render(params('github-ci', DIRECT, 'ci_failed')))['Payload URL']
    for (const name of ['workflow_run-failure', 'workflow_run-success']) {
      const r = recorded('github').find((x) => x.name === name)
      if (r) await replay(only, r.headers, r.body)
    }
    expect(titles(await rows('github-ci'))).toEqual(['test failed on master · octo-org/octo-repo'])
  },
  // A replay (see the file's comment): a GitLab container is too heavy for CI.
  gitlab: async (s) => {
    const f = fieldsOf(s.render(params('gitlab', DIRECT)))
    await replayAll('gitlab', 'gitlab', f.URL, { [f['Header name']]: f['Header value'] })
    const pipelines = (await rows('gitlab')).filter((r) => (r.title ?? '').startsWith('Pipeline '))
    expect(titles(pipelines)).toEqual(['Pipeline passed on master · gitlab-org/gitlab-test'])
  },
  // The steps themselves, on a manager's layout in a temporary folder with
  // this machine's python3 as Wazuh's: the install, --configure twice (one
  // block, saying what the step says), then the integration as
  // wazuh-integratord runs it with each real alert
  // (internal/tmpl/testdata/wazuh), a placeholder token, nowhere to send, and
  // --check-connection. A real manager following the steps is
  // .github/workflows/wazuh.yml's (e2e/wazuh.spec.ts).
  wazuh: async (s) => {
    const r = s.render(params('wazuh', DIRECT))
    if (r.kind !== 'steps') throw new Error('the Wazuh entry has no steps')
    const home = join(dir, 'ossec')
    for (const d of ['integrations', 'logs', 'etc', 'framework/python/bin']) mkdirSync(join(home, d), { recursive: true })
    const python = spawnSync('sh', ['-c', 'command -v python3'], { encoding: 'utf8' }).stdout.trim()
    symlinkSync(python, join(home, 'framework/python/bin/python3'))
    writeFileSync(join(home, 'etc', 'ossec.conf'), '<ossec_config>\n  <global>\n    <jsonout_output>yes</jsonout_output>\n  </global>\n</ossec_config>\n')
    // The modes Wazuh installs (the script refuses a /var/ossec others can write, and an ossec.conf its group cannot read).
    chmodSync(home, 0o750)
    for (const d of ['etc', 'logs']) chmodSync(join(home, d), 0o770)
    chmodSync(join(home, 'etc', 'ossec.conf'), 0o660)
    // As shown, with /var/ossec here (the script finds its paths from where it is, so the real path).
    const real = realpathSync(home)
    const sh = (code: string) => {
      const out = spawnSync('sh', ['-c', code.replaceAll('/var/ossec', real)], { encoding: 'utf8', timeout: 30_000 })
      return { status: out.status, out: `${out.stdout}${out.stderr}`.replaceAll(real, '/var/ossec').trim() }
    }
    const runs = (flag: string) => {
      const step = r.steps.find((x) => x.code?.text.startsWith(`/var/ossec/integrations/custom-skirl ${flag}`))
      if (!step?.code) throw new Error(`no step runs custom-skirl ${flag}`)
      return { ...step, code: step.code }
    }
    const install = r.steps[0].code?.text ?? ''
    expect(install).toContain("custom-skirl.py <<'SKIRL_EOF'")
    expect(sh(install).status).toBe(0)
    chmodSync(join(home, 'integrations', 'custom-skirl'), 0o750)
    const configure = runs('--configure')
    const first = sh(configure.code.text)
    expect(redact(first.out)).toBe(configure.prints)
    const original = readFileSync(join(home, 'etc', 'ossec.conf.skirl-backup'), 'utf8')
    const again = sh(configure.code.text)
    // On Linux, DIRECT is the Docker bridge's address: plain http to another address than the loopback, which the step warns about (COMP3).
    const plain = wazuhPlainWarning(DIRECT)
    expect(redact(again.out)).toBe(
      [
        'Replaced the custom-skirl block in /var/ossec/etc/ossec.conf with this one (as it was before Skirl first changed it: /var/ossec/etc/ossec.conf.skirl-backup, kept).',
        ...(plain ? [`${plain}.`] : []),
      ].join('\n'),
    )
    // The first run's copy stays: ossec.conf as it was before Skirl, not Skirl's own block.
    expect(readFileSync(join(home, 'etc', 'ossec.conf.skirl-backup'), 'utf8')).toBe(original)
    expect(original).not.toContain('custom-skirl')
    const conf = readFileSync(join(home, 'etc', 'ossec.conf'), 'utf8')
    expect(conf.match(/<name>custom-skirl<\/name>/g)).toHaveLength(1)
    expect(conf).toContain('<jsonout_output>yes</jsonout_output>')
    const url = /<hook_url>(.*?)<\/hook_url>/.exec(conf)?.[1] ?? ''
    const key = /<api_key>(.*?)<\/api_key>/.exec(conf)?.[1] ?? ''
    expect(url).toContain('/wazuh?template=wazuh')
    expect(key).toBe(tokens.wazuh)
    const script = join(home, 'integrations', 'custom-skirl.py')
    const deliver = (alert: string, hook = url, token = key) => spawnSync('python3', [script, alert, token, hook, '', '', '10', '3'], { encoding: 'utf8', timeout: 30_000 })
    const samples = readdirSync('../internal/tmpl/testdata/wazuh').filter((f) => f.endsWith('.json') && f !== 'snapshots.json')
    const snaps = JSON.parse(readFileSync('../internal/tmpl/testdata/wazuh/snapshots.json', 'utf8')) as Record<string, { title: string; dropped?: string }>
    expect(samples.length).toBeGreaterThanOrEqual(8)
    for (const f of samples) {
      const file = join(dir, `alert-${f}`)
      writeFileSync(file, JSON.stringify((JSON.parse(readFileSync(`../internal/tmpl/testdata/wazuh/${f}`, 'utf8')) as { body: unknown }).body))
      const out = deliver(file)
      expect(out.status, redact(`${f}: ${out.stderr}`)).toBe(0)
    }
    const want = samples.filter((f) => !snaps[f]?.dropped).map((f) => snaps[f].title)
    // Every alert arrived; the same rule's alerts are one row, ×N.
    expect(everyTitle(await rows('wazuh')).sort()).toEqual(want.sort())
    const logOf = () => readFileSync(join(home, 'logs', 'integrations.log'), 'utf8').trim().split('\n')
    // Nowhere to send: exit 1, one line in the log, no token in it.
    const one = join(dir, `alert-${samples[0]}`)
    expect(deliver(one, 'http://127.0.0.1:9/wazuh?template=wazuh').status).toBe(1)
    expect(logOf()).toHaveLength(1)
    expect(logOf()[0]).toContain('custom-skirl: could not post alert')
    expect(logOf()[0]).toContain('refused the connection')
    // A token with dots (a masked one, or an older Skirl's placeholder): named as such, not as a bad address.
    expect(deliver(one, url, 'tk_••••••••••••').status).toBe(2)
    expect(logOf()[1]).toContain('the <api_key> has dots in it, so it is not a token')
    // A wrong address: named as the address.
    expect(deliver(one, 'notify.example.com/wazuh', key).status).toBe(2)
    expect(logOf()[2]).toContain('the <hook_url> must start with https:// or http://')
    expect(logOf().join('\n').includes(key)).toBe(false)
    // The connection check: a sample alert, with ossec.conf's address and token; it says what the step says.
    const check = runs('--check-connection')
    const checked = sh(check.code.text)
    expect(checked.status).toBe(0)
    expect(redact(checked.out)).toBe(check.prints)
    expect(titles(await rows('wazuh')).filter((t) => (t ?? '').startsWith("Skirl's connection check from "))).toHaveLength(1)
  },
  // The compose file's values, posted as the companion posts its notices
  // (internal/tmpl/testdata/docker, made by its rules from real events). The
  // companion itself against a real daemon is e2e/docker.spec.ts.
  docker: async (s) => {
    const r = s.render(params('docker', DIRECT))
    const compose = (r.kind === 'steps' ? r.steps : []).map((x) => x.code?.text ?? '').find((t) => t.includes('socket-proxy:')) ?? ''
    const url = /SKIRL_URL: (\S+)/.exec(compose)?.[1] ?? ''
    const token = /SKIRL_TOKEN: (\S+)/.exec(compose)?.[1] ?? ''
    expect(url).toBe(`${DIRECT}/docker`)
    expect(token).toBe(tokens.docker)
    const dir = '../internal/tmpl/testdata/docker'
    const samples = readdirSync(dir).filter((f) => f.endsWith('.json') && f !== 'snapshots.json')
    const snaps = JSON.parse(readFileSync(`${dir}/snapshots.json`, 'utf8')) as Record<string, { title: string; dropped?: string; sequence_id?: string }>
    for (const f of samples) {
      const c = JSON.parse(readFileSync(`${dir}/${f}`, 'utf8')) as { events: string; body: unknown }
      await replay(`${url}?template=docker&events=${c.events}`, { Authorization: `Bearer ${token}` }, c.body)
    }
    // One row per sequence: a recovery takes the place of its crash (the last one sent).
    const latest = new Map<string, string>()
    for (const f of samples.filter((x) => !snaps[x]?.dropped)) latest.set(snaps[f].sequence_id || f, snaps[f].title)
    expect(titles(await rows('docker')).sort()).toEqual([...latest.values()].sort())
    expect(titles(await rows('docker'))).toContain('Resolved: nextcloud is running again · pve01')
    expect(titles(await rows('docker'))).not.toContain('nextcloud crashed · pve01')
  },
  webhook: async (s) => {
    // As it is: the generic template, with no template written (docs/specs/T1b.md, section 1).
    const f = fieldsOf(s.render(params('webhook', DIRECT)))
    expect(f.URL).toContain('?template=generic')
    await replay(f.URL, { [f['Header name']]: f['Header value'] }, { monitor: { name: 'Nightly backup' }, msg: '14 VMs, no errors.', status: 'up' })
    // With a template an admin wrote in Admin → Templates (here through its API).
    const parts = { title: '{{ .job }} finished', message: '{{ .result }}', priority: null, tags: null, click: null, sequence_id: null, event: null, actions: [], events: [], reply: '' }
    expect((await admin.put('/api/v1/admin/templates/backup', { data: parts })).status()).toBe(201)
    const named = fieldsOf(s.render({ ...params('webhook', DIRECT), template: 'backup' }))
    await replay(named.URL, { [named['Header name']]: named['Header value'] }, { job: 'Nightly backup', result: '14 VMs, no errors.' })
    const got = await rows('webhook')
    expect(got.map((x) => `${x.title} | ${x.message}`).sort()).toEqual(['Nightly backup finished | 14 VMs, no errors.', 'Nightly backup | 14 VMs, no errors.'].sort())
  },
}

/** The topic each entry's runner sends to with the steps as shown. */
const TOPIC_OF: Record<WebhookId, TopicName> = {
  grafana: 'grafana', alertmanager: 'alertmanager', wazuh: 'wazuh', docker: 'docker', github: 'github',
  gitea: 'gitea', gitlab: 'gitlab', slack: 'am-slack', discord: 'am-discord', webhook: 'webhook',
}

for (const s of WEBHOOKS) {
  test(`${s.label}: the snippet's values deliver`, async () => {
    test.setTimeout(s.id === 'grafana' ? 600_000 : 240_000)
    await RUNNERS[s.id](s)
    // Followed with the default settings, and delivered (e2e/senderRuns.ts).
    expect(withDefaults.has(TOPIC_OF[s.id]), `${s.label}: the steps were followed with the default events`).toBe(true)
    expect((await rows(TOPIC_OF[s.id])).length, `${s.label}: a message arrived`).toBeGreaterThan(0)
  })
}

test('every entry has a runner, and no token reached Skirl’s log', () => {
  expect(Object.keys(RUNNERS).sort()).toEqual(WEBHOOKS.map((s) => s.id).sort())
  expect(Object.keys(RUNNERS).sort()).toEqual(runsIn('webhooks.spec.ts'))
  const log = readFileSync('e2e-results/server-webhooks.log', 'utf8')
  expect(log).toContain('path=/am-slack ')
  for (const x of secrets) expect(log.includes(x), 'a secret in the server log').toBe(false)
})
