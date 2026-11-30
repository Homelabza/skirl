// SPDX-License-Identifier: AGPL-3.0-only

// dist/build.json = {"build":"<id>"}: the build the service worker of this
// web app reports (__SKIRL_BUILD__, the same id), for the server to read
// from the embedded files and compare with what devices report
// (docs/specs/T5.md, section 2). A fixed name, outside assets/ and its
// content hashing; internal/webui serves it like any other file.

import { execFileSync } from 'node:child_process'
import type { Plugin } from 'vite'

/** Runs git in dir and returns what it printed, or null when it could not. */
export type Git = (args: string[]) => string | null

function runGit(dir: string): Git {
  return (args) => {
    try {
      return execFileSync('git', ['-C', dir, ...args], { encoding: 'utf8', stdio: ['ignore', 'pipe', 'ignore'], timeout: 10_000 }).trim()
    } catch {
      return null
    }
  }
}

/**
 * The build's id: a time in milliseconds, base 36, so that one commit gives
 * one bundle (SEC1 CI7) and every other build a new id, which the service
 * worker's cache names and the devices' "Needs to open Skirl once" rely on.
 *
 * - SOURCE_DATE_EPOCH (seconds), when set: the release, `make docker` and the
 *   Dockerfile pass the commit's time (reproducible-builds.org's variable).
 * - Otherwise the commit's time, read from git, when nothing the web app is
 *   built from (web/ and docs/help/) differs from that commit.
 * - Otherwise, a tree with changes or no git at all, the time of the build.
 */
export function webBuildId(env: Record<string, string | undefined> = process.env, git: Git = runGit(process.cwd()), now: () => number = Date.now): string {
  const epoch = env.SOURCE_DATE_EPOCH
  if (epoch !== undefined && epoch !== '') {
    if (!/^[0-9]{1,12}$/.test(epoch)) throw new Error(`SOURCE_DATE_EPOCH=${JSON.stringify(epoch)}: want the seconds since 1970, such as the commit's (git log -1 --format=%ct)`)
    return (Number(epoch) * 1000).toString(36)
  }
  // Untracked files count as changes; ignored ones (node_modules, dist) do not.
  if (git(['status', '--porcelain', '--', '.', '../docs/help']) === '') {
    const time = git(['log', '-1', '--format=%ct'])
    if (time && /^[0-9]{1,12}$/.test(time)) return (Number(time) * 1000).toString(36)
  }
  return now().toString(36)
}

export function buildId(id: string): Plugin {
  return {
    name: 'skirl-build-id',
    apply: 'build',
    generateBundle() {
      this.emitFile({ type: 'asset', fileName: 'build.json', source: JSON.stringify({ build: id }) })
    },
  }
}
