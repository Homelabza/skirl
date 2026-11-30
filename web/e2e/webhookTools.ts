// SPDX-License-Identifier: AGPL-3.0-only

// The real tools for webhooks.spec.ts: pinned containers, a Skirl they can
// reach, and the recorded requests the replays send.
import { type ChildProcess, execFileSync, spawn, spawnSync } from 'node:child_process'
import { mkdirSync, openSync, readdirSync, readFileSync } from 'node:fs'
import { join, resolve } from 'node:path'
import { CONTAINER_HOST, NO_DNS } from './hostaddr.ts'
import { image } from './images.ts'
import { skirlEnv } from './setupToken.ts'

/** Exact images, by tag and digest (images.Dockerfile), so a new release or a moved tag cannot change what the tests prove. */
export const IMAGES = {
  alertmanager: image('alertmanager'),
  gitea: image('gitea'),
  grafana: image('grafana'),
}

export const PORT = Number(process.env.SKIRL_E2E_HOOK_PORT ?? 18540)
/** Skirl from this process. */
export const DIRECT = `http://${CONTAINER_HOST}:${PORT}`
/** Skirl from inside a container: on Linux host.docker.internal is the Docker bridge, so Skirl listens on every address there. */
export const FROM_CONTAINER = `http://host.docker.internal:${PORT}`

export function dockerAvailable(): boolean {
  return spawnSync('docker', ['info'], { stdio: 'ignore', timeout: 15_000 }).status === 0
}

export function pull(image: string) {
  if (spawnSync('docker', ['image', 'inspect', image], { stdio: 'ignore' }).status !== 0) {
    execFileSync('docker', ['pull', '-q', image], { stdio: 'ignore', timeout: 600_000 })
  }
}

/** docker run -d, reaching the host as host.docker.internal, and resolving nothing outside (NO_DNS). */
export function runContainer(name: string, args: string[], image: string, cmd: string[] = []) {
  spawnSync('docker', ['rm', '-f', '-v', name], { stdio: 'ignore' })
  execFileSync('docker', ['run', '-d', '--name', name, '--add-host', 'host.docker.internal:host-gateway', ...NO_DNS, ...args, image, ...cmd], { stdio: 'ignore' })
}

export function removeContainer(name: string) {
  spawnSync('docker', ['rm', '-f', '-v', name], { stdio: 'ignore' })
}

export function dockerExec(name: string, args: string[], user?: string): string {
  // stderr is kept, not printed: it ends up in the error if the command fails.
  return execFileSync('docker', ['exec', ...(user ? ['-u', user] : []), name, ...args], { encoding: 'utf8', timeout: 60_000, stdio: ['ignore', 'pipe', 'pipe'] })
}

/** A container's log, for the record (e2e-results). */
export function containerLog(name: string): string {
  const r = spawnSync('docker', ['logs', name], { encoding: 'utf8' })
  return `${r.stdout}${r.stderr}`
}

export async function until(what: string, ok: () => Promise<boolean>, ms = 120_000) {
  const end = Date.now() + ms
  for (;;) {
    try {
      if (await ok()) return
    } catch {
      // not up yet
    }
    if (Date.now() > end) throw new Error(`timed out waiting for ${what}`)
    await new Promise((r) => setTimeout(r, 500))
  }
}

/** A fresh Skirl, its log in e2e-results/server-webhooks.log. */
export async function startSkirl(dataDir: string): Promise<ChildProcess> {
  mkdirSync('e2e-results', { recursive: true })
  const log = openSync('e2e-results/server-webhooks.log', 'w')
  // On CONTAINER_HOST (hostaddr.ts): the containers reach it, the machine's network does not.
  const listen = `${CONTAINER_HOST}:${PORT}`
  const child = spawn(resolve(process.env.SKIRL_BIN ?? '../skirl-e2e'), ['serve', '--listen', listen, '--data-dir', dataDir], { stdio: ['ignore', log, log], env: skirlEnv() })
  await until('Skirl', async () => (await fetch(`${DIRECT}/v1/health`)).ok, 15_000)
  return child
}

/** A request recorded from a tool or published by its makers (internal/tmpl/testdata/recorded; THIRD_PARTY_NOTICES.md). */
export type Recorded = { name: string; source: string; headers: Record<string, string>; body: unknown }

export function recorded(tool: 'github' | 'gitlab'): Recorded[] {
  const dir = resolve('../internal/tmpl/testdata/recorded', tool)
  return readdirSync(dir)
    .filter((f) => f.endsWith('.json'))
    .sort()
    .map((f) => ({ name: f.replace(/\.json$/, ''), ...(JSON.parse(readFileSync(join(dir, f), 'utf8')) as Omit<Recorded, 'name'>) }))
}
