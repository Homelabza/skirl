// SPDX-License-Identifier: AGPL-3.0-only

// docs/specs/T1c.md, "Acceptance": the Docker companion against a real
// Docker daemon, a docker:dind of its own (so the daemon can be restarted,
// and nothing touches the runner's). Both compose files the Docker entry
// shows run as they are, the image built from cmd/skirl-docker/Dockerfile
// under the name they use: the safer one with the default events, to the
// topic docker, which must get exactly the expected messages and no others;
// the simple one with every event, to docker-all. Then the daemon restarts,
// Skirl is away for 2 minutes, the proxy goes away and comes back, and the
// proxy refuses a write. Skipped unless SKIRL_E2E_DOCKER is set (ci.yml).

import { randomBytes } from 'node:crypto'
import { mkdtempSync, openSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { type ChildProcess, spawn, spawnSync } from 'node:child_process'
import { type APIRequestContext, expect, request, test } from '@playwright/test'
import { COMPANION_IMAGE, companionCompose, COMPANION_TEST } from '../src/topic/dockerCompanion.ts'
import { WEBHOOKS } from '../src/topic/webhookSnippets.ts'
import { publishTokenName } from '../src/topic/topicLib.ts'
import { CONTAINER_HOST } from './hostaddr.ts'
import { image } from './images.ts'
import { SETUP_HEADERS, skirlEnv } from './setupToken.ts'
import { DIRECT, PORT, removeContainer, until } from './webhookTools.ts'

/** Docker 29.10.1 (API 1.57), the docker:dind image by tag and multi-platform digest (images.Dockerfile). */
const DIND_IMAGE = image('dind')
const BUSYBOX = image('busybox')
const BUSYBOX_BEFORE = image('busybox-before')
const BOX = `skirl-dind${process.env.SKIRL_E2E_ID ?? ''}`
const ADMIN = { username: 'ops', password: randomBytes(18).toString('base64url') }
const SAFER = 'skirl-safer'
const SIMPLE = 'skirl-simple'

test.skip(!process.env.SKIRL_E2E_DOCKER, 'a real Docker daemon in docker:dind: ci.yml sets SKIRL_E2E_DOCKER')
test.describe.configure({ mode: 'serial' })

let skirl: ChildProcess | null = null
let dir = ''
let admin: APIRequestContext
let docker = ''
const tokens: Record<string, string> = {}

function startSkirl() {
  const log = openSync(join('e2e-results', 'server-docker.log'), 'a')
  skirl = spawn(resolve(process.env.SKIRL_BIN ?? '../skirl-e2e'), ['serve', '--listen', `${CONTAINER_HOST}:${PORT}`, '--data-dir', join(dir, 'data')], { stdio: ['ignore', log, log], env: skirlEnv() })
  return until('Skirl', async () => (await fetch(`${DIRECT}/v1/health`)).ok, 15_000)
}

async function stopSkirl() {
  if (skirl && skirl.exitCode === null) await new Promise((ok) => (skirl?.once('exit', ok), skirl?.kill('SIGTERM')))
  skirl = null
}

/** A docker command against the box's daemon; its output, or it throws. */
function d(...args: string[]): string {
  const r = spawnSync('docker', ['-H', docker, ...args], { encoding: 'utf8', timeout: 600_000 })
  if (r.status !== 0) throw new Error(`docker ${args.join(' ')}: exit ${r.status}: ${(r.stderr || r.stdout).split(tokens.docker || '\0').join('[redacted]').slice(-1500)}`)
  return r.stdout
}

/** Like d, for one that must fail; its output. */
function dFails(...args: string[]): string {
  const r = spawnSync('docker', ['-H', docker, ...args], { encoding: 'utf8', timeout: 120_000 })
  expect(r.status, `docker ${args.join(' ')} should fail`).not.toBe(0)
  return `${r.stdout}${r.stderr}`
}

const compose = (project: string, ...args: string[]) => d('compose', '-p', project, '-f', join(dir, `${project}.yml`), ...args)

type Row = { title?: string; message: string; priority?: number; updates?: number; seq?: number }

async function rows(topic: string): Promise<Row[]> {
  const res = await admin.get(`/api/v1/messages?topic=${topic}&limit=100`)
  return ((await res.json()) as { messages: Row[] }).messages
}

const titles = async (topic: string) => (await rows(topic)).map((r) => r.title ?? '').sort()

test.beforeAll(async () => {
  test.setTimeout(900_000)
  dir = mkdtempSync(join(tmpdir(), 'skirl-e2e-docker-'))
  await startSkirl()
  admin = await request.newContext({ baseURL: DIRECT })
  expect((await admin.post('/api/v1/setup/admin', { data: ADMIN, headers: SETUP_HEADERS })).status()).toBe(201)
  for (const topic of ['docker', 'docker-all']) {
    expect((await admin.post('/api/v1/topics', { data: { name: topic, visibility: 'private' } })).status()).toBe(201)
    const res = await admin.post('/api/v1/tokens', { data: { name: publishTokenName(topic), topic, can_read: false, can_publish: true } })
    tokens[topic] = ((await res.json()) as { token: string }).token
  }
  // The daemon: dockerd in a loop, so stopping it restarts it. Its own
  // networks are away from 172.17/16, so that from its containers
  // CONTAINER_HOST is the runner's bridge, where Skirl listens, not the box's.
  removeContainer(BOX)
  const started = spawnSync('docker', ['run', '-d', '--privileged', '--name', BOX, '-e', 'DOCKER_TLS_CERTDIR=', '--entrypoint', 'sh', DIND_IMAGE, '-c',
    'while :; do dockerd-entrypoint.sh dockerd --host=tcp://0.0.0.0:2375 --host=unix:///var/run/docker.sock --tls=false --bip=10.111.0.1/24 --default-address-pool base=10.112.0.0/16,size=24 >>/var/log/dockerd.log 2>&1; sleep 1; done'], { encoding: 'utf8', timeout: 600_000 })
  expect(started.status, started.stderr).toBe(0)
  const ip = spawnSync('docker', ['inspect', '-f', '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}', BOX], { encoding: 'utf8' }).stdout.trim()
  docker = `tcp://${ip}:2375`
  await until('the daemon', async () => (await fetch(`http://${ip}:2375/_ping`)).ok, 120_000)
  d('pull', '-q', BUSYBOX)
  // The image under the name its compose files give it (VERSION's tag,
  // written by scripts/release install-docs), built from the repository.
  // Plain progress, not -q: a failed build's error then ends with the
  // failing step's last lines.
  d('build', '--progress=plain', '-f', resolve('../cmd/skirl-docker/Dockerfile'), '-t', COMPANION_IMAGE, '--build-arg', 'VERSION=e2e', resolve('..'))
})

test.afterAll(async () => {
  if (docker) {
    for (const p of [SAFER, SIMPLE]) {
      const logs = spawnSync('docker', ['-H', docker, 'compose', '-p', p, '-f', join(dir, `${p}.yml`), 'logs', '--no-color'], { encoding: 'utf8' })
      writeFileSync(join('e2e-results', `companion-${p}.log`), `${logs.stdout}${logs.stderr}`.split(tokens.docker ?? '\0').join('[redacted]').split(tokens['docker-all'] ?? '\0').join('[redacted]'))
    }
  }
  removeContainer(BOX)
  await admin?.dispose()
  await stopSkirl()
  if (dir) rmSync(dir, { recursive: true, force: true })
})

test('the two compose files, as the Docker entry shows them, start and check out', async () => {
  test.setTimeout(300_000)
  const entry = WEBHOOKS.find((s) => s.id === 'docker')
  if (!entry) throw new Error('no Docker entry')
  // From inside the box's containers, Skirl is where the box itself reaches it.
  const server = `http://${CONTAINER_HOST}:${PORT}`
  const all = 'crash,oom,unhealthy,recovered,restart_loop,stopped,started,restarted,updated'
  const shown = entry.render({ server, topic: 'docker', token: tokens.docker, username: ADMIN.username, events: '' })
  if (shown.kind !== 'steps') throw new Error('steps')
  // The page's own files, exactly (the safer form first, the simple one second).
  const safer = shown.steps[0].code?.text ?? ''
  expect(safer).toBe(companionCompose({ server, topic: 'docker', token: tokens.docker, username: '', events: '' }, 'safer'))
  writeFileSync(join(dir, `${SAFER}.yml`), safer)
  writeFileSync(join(dir, `${SIMPLE}.yml`), companionCompose({ server, topic: 'docker-all', token: tokens['docker-all'], username: '', events: all }, 'simple'))
  expect(shown.steps.find((s) => s.code?.text === 'docker compose up -d')).toBeTruthy()
  compose(SAFER, 'up', '-d')
  compose(SIMPLE, 'up', '-d')
  // The check, as the page runs it, says what the page says it does.
  const check = shown.steps.find((s) => s.code?.text.startsWith('docker compose exec'))
  expect(check?.code?.text).toBe('docker compose exec skirl-docker /skirl-docker check')
  let out = ''
  await until('the check', async () => {
    out = spawnSync('docker', ['-H', docker, 'compose', '-p', SAFER, '-f', join(dir, `${SAFER}.yml`), 'exec', 'skirl-docker', '/skirl-docker', 'check'], { encoding: 'utf8' }).stdout
    return out.trim().endsWith('OK')
  }, 60_000)
  const lines = out.trim().split('\n')
  const want = (check?.prints ?? '').split('\n')
  expect(lines[0]).toBe(want[0])
  expect(lines[1]).toMatch(/^Docker: 29\.10\.1 \(API 1\.57\), on \S+$/)
  expect(lines[2]).toBe(want[2])
  expect(lines[3]).toBe(want[3])
  expect(lines.find((l) => l.startsWith('Leaving out'))).toMatch(/\(itself\)/)
  expect(lines.at(-1)).toBe('OK')
})

test('each case of section 2 against the daemon: exactly the expected messages', async () => {
  test.setTimeout(600_000)
  // On purpose, and by themselves: nothing with the defaults.
  run('--name', 't-stop', BUSYBOX, 'sleep', '1000')
  await new Promise((r) => setTimeout(r, 1500))
  d('stop', '-t', '2', 't-stop')
  run('--name', 't-kill', BUSYBOX, 'sleep', '1000')
  await new Promise((r) => setTimeout(r, 1500))
  d('kill', 't-kill')
  // A restart (docs/specs/T2.md, section 4): one "restarted", never a stopped and a started.
  run('--name', 't-restart', BUSYBOX, 'sleep', '1000')
  await new Promise((r) => setTimeout(r, 1500))
  d('restart', '-t', '2', 't-restart')
  run('--name', 't-exit0', BUSYBOX, 'sh', '-c', 'sleep 1; exit 0')
  // Problems.
  run('--name', 't-exit1', BUSYBOX, 'sh', '-c', 'sleep 1; exit 1')
  run('--name', 't-oom', '--memory', '16m', '--memory-swap', '16m', BUSYBOX, 'sh', '-c', 'sleep 1; tail /dev/zero')
  run('--name', 't-unhealthy', '--health-cmd', 'echo checking; exit 1', '--health-interval', '1s', '--health-retries', '2', BUSYBOX, 'sleep', '1000')
  // A crash, then a restart that stays up: one message, resolved.
  run('--name', 't-recover', '--restart', 'on-failure:1', BUSYBOX, 'sh', '-c', 'if [ -f /tmp/once ]; then sleep 1000; else touch /tmp/once; sleep 1; exit 5; fi')
  // A restart loop: one message.
  run('--name', 't-loop', '--restart', 'always', BUSYBOX, 'sh', '-c', 'sleep 1; exit 3')
  // The page's own test: a container that exits 3 at once (docker run passes its code on).
  const words = (COMPANION_TEST.replace(/^docker /, '').match(/'[^']*'|\S+/g) ?? []).map((a) => a.replace(/^'|'$/g, ''))
  expect(spawnSync('docker', ['-H', docker, ...words], { encoding: 'utf8', timeout: 120_000 }).status).toBe(3)
  // A watched stack: up, an image update (recreated), down. Nothing.
  const stack = join(dir, 'stack.yml')
  writeFileSync(stack, `services:\n  web:\n    image: \${IMG}\n    command: ["sleep", "1000"]\n    stop_grace_period: 2s\n`)
  d('pull', '-q', BUSYBOX_BEFORE)
  const env = (img: string) => spawnSync('docker', ['-H', docker, 'compose', '-p', 'app', '-f', stack, 'up', '-d'], { encoding: 'utf8', env: { ...process.env, IMG: img } })
  expect(env(BUSYBOX_BEFORE).status).toBe(0)
  await new Promise((r) => setTimeout(r, 2000))
  expect(env(BUSYBOX).status).toBe(0)
  await new Promise((r) => setTimeout(r, 2000))
  expect(spawnSync('docker', ['-H', docker, 'compose', '-p', 'app', '-f', stack, 'down'], { encoding: 'utf8', env: { ...process.env, IMG: BUSYBOX } }).status).toBe(0)

  const expected = [
    'Resolved: t-recover is running again · ',
    'skirl-crash-test crashed · ',
    't-exit1 crashed · ',
    't-loop keeps restarting · ',
    't-oom ran out of memory · ',
    't-unhealthy is unhealthy · ',
  ]
  await until('the default messages', async () => {
    const got = await titles('docker')
    return expected.every((e) => got.some((t) => t.startsWith(e)))
  }, 120_000)
  d('rm', '-f', 't-loop', 't-unhealthy', 't-recover')
  await new Promise((r) => setTimeout(r, 8000)) // nothing more may come
  const got = await rows('docker')
  expect(got.map((r) => (r.title ?? '').replace(/ · \S+$/, ' · ')).sort()).toEqual(expected)
  // The crash and its recovery are one message; the loop replaced its crash.
  expect(got.find((r) => r.title?.startsWith('Resolved: t-recover'))?.updates).toBe(1)
  expect(got.find((r) => r.title?.startsWith('t-loop'))?.updates).toBe(1)
  expect(got.find((r) => r.title?.startsWith('t-unhealthy'))?.message).toContain('checking')
  expect(got.find((r) => r.title?.startsWith('t-oom'))?.message).toContain('16 MiB')
  for (const r of got) expect(r.priority, r.title).toBe(r.title?.startsWith('Resolved') ? 2 : 4)
  // Every event on (docker-all): the stops, the starts, the restart and the
  // update too, Activity at the lowest priority. A stop waits 30 s for a
  // start that would make it a restart.
  const activity = ['t-stop stopped', 't-kill stopped', 't-exit0 stopped', 't-stop started', 't-restart started', 't-restart restarted', 'app-web-1 has a new image', 'app-web-1 stopped']
  let every: string[] = []
  await until('every Activity message', async () => {
    every = await titles('docker-all')
    return activity.every((t) => every.some((x) => x.startsWith(`${t} · `)))
  }, 120_000)
  expect(every.filter((x) => x.startsWith('t-restart ')).map((x) => x.replace(/ · \S+$/, '')).sort(), every.join(' | ')).toEqual(['t-restart restarted', 't-restart started'])
  for (const r of await rows('docker-all')) {
    if (activity.some((t) => r.title?.startsWith(`${t} · `))) expect(r.priority, r.title).toBe(1)
  }
})

test('the daemon restarting says nothing', async () => {
  test.setTimeout(300_000)
  const before = (await rows('docker')).length
  run('--name', 't-always', '--restart', 'always', BUSYBOX, 'sleep', '100000')
  await new Promise((r) => setTimeout(r, 3000))
  spawnSync('docker', ['exec', BOX, 'pkill', 'dockerd'])
  const ip = docker.slice('tcp://'.length, -':2375'.length)
  await new Promise((r) => setTimeout(r, 3000))
  await until('the daemon again', async () => (await fetch(`http://${ip}:2375/_ping`)).ok, 120_000)
  await until('the companion again', async () => compose(SAFER, 'ps', '--format', '{{.Service}} {{.State}}').includes('skirl-docker running'), 120_000)
  await until('t-always again', async () => d('inspect', '-f', '{{.State.Running}}', 't-always').trim() === 'true', 60_000)
  await new Promise((r) => setTimeout(r, 15_000))
  expect((await rows('docker')).length).toBe(before)
  d('rm', '-f', 't-always')
})

test('Skirl away for 2 minutes: what happened arrives once it is back, in order, once each', async () => {
  test.setTimeout(600_000)
  await stopSkirl()
  for (const name of ['t-away-1', 't-away-2', 't-away-3']) {
    run('--name', name, BUSYBOX, 'sh', '-c', 'exit 7')
    await new Promise((r) => setTimeout(r, 2000))
  }
  await new Promise((r) => setTimeout(r, 120_000 - 6000))
  await startSkirl()
  await until('the three', async () => (await titles('docker')).filter((t) => t.startsWith('t-away-')).length === 3, 120_000)
  await new Promise((r) => setTimeout(r, 5000))
  const away = (await rows('docker')).filter((r) => r.title?.startsWith('t-away-'))
  expect(away.map((r) => r.updates ?? 0)).toEqual([0, 0, 0])
  // Newest first: so 3, 2, 1.
  expect(away.map((r) => r.title?.slice(0, 8))).toEqual(['t-away-3', 't-away-2', 't-away-1'])
})

test('the proxy away and back: the companion asks for what it missed', async () => {
  test.setTimeout(300_000)
  compose(SAFER, 'stop', 'socket-proxy')
  run('--name', 't-gap', BUSYBOX, 'sh', '-c', 'exit 9')
  await new Promise((r) => setTimeout(r, 3000))
  compose(SAFER, 'start', 'socket-proxy')
  await until('t-gap', async () => (await titles('docker')).some((t) => t.startsWith('t-gap crashed')), 120_000)
})

test('the safer form refuses writes: creating a container, running a command in one', () => {
  const companion = compose(SAFER, 'ps', '-q', 'skirl-docker').trim()
  // From the companion's own network namespace, which -allowfrom lets in.
  const ask = (...args: string[]) => dFails('run', '--rm', '--network', `container:${companion}`, BUSYBOX, 'wget', '-q', '-S', '-O', '/dev/null', ...args)
  expect(ask('--post-data', '{}', 'http://socket-proxy:2375/v1.57/containers/create')).toContain('405')
  expect(ask('--post-data', '{"Cmd":["id"]}', `http://socket-proxy:2375/v1.57/containers/${companion}/exec`)).toContain('405')
  expect(ask('http://socket-proxy:2375/v1.57/images/json')).toContain('403')
  expect(ask(`http://socket-proxy:2375/v1.57/containers/${companion}/archive?path=/`)).toContain('403')
  // And what it needs passes.
  const ok = d('run', '--rm', '--network', `container:${companion}`, BUSYBOX, 'wget', '-q', '-O', '-', 'http://socket-proxy:2375/v1.57/version')
  expect(ok).toContain('"ApiVersion":"1.57"')
})

function run(...args: string[]) {
  return d('run', '-d', ...args)
}
