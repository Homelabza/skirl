// SPDX-License-Identifier: AGPL-3.0-only

// RC1, section 5: no end-to-end test is left out of CI. Every Playwright
// project of playwright.config.ts is run by a workflow (--project=<name>),
// and a spec that skips itself unless the machine has something (Docker, a
// Python venv, a container's address) is told by a variable the workflow
// sets that it is in CI, so there it runs or fails, never passes as skipped.
// The WebKit and Firefox projects (SKIRL_E2E_BROWSERS) are by hand: CI
// installs Chromium only.

import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const WEB = fileURLToPath(new URL('..', import.meta.url))
const WORKFLOWS = join(WEB, '../.github/workflows')
const CI = readdirSync(WORKFLOWS)
  .filter((f) => f.endsWith('.yml'))
  .map((f) => readFileSync(join(WORKFLOWS, f), 'utf8'))
  .join('\n')

function specs(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) => {
    const p = join(dir, e.name)
    if (e.isDirectory()) return specs(p)
    return e.name.endsWith('.spec.ts') ? [p] : []
  })
}

/** The variables a top-level test.skip of a spec waits for, directly or through a constant read from one. */
function skipVariables(src: string): { condition: string; variables: string[] }[] {
  return [...src.matchAll(/^test\.skip\((.+)\)$/gm)].map((m) => {
    const condition = m[1]
    const direct = [...condition.matchAll(/process\.env\.(\w+)/g)].map((v) => v[1])
    const named = [...condition.matchAll(/\b([A-Z][A-Z0-9_]*)\b/g)].flatMap((id) => {
      const from = new RegExp(`^const ${id[1]} = process\\.env\\.(\\w+)`, 'm').exec(src)
      return from ? [from[1]] : []
    })
    return { condition, variables: [...new Set([...direct, ...named])] }
  })
}

describe('RC1 §5: every end-to-end test runs in CI', () => {
  it('every Playwright project is run by a workflow', () => {
    const config = readFileSync(join(WEB, 'playwright.config.ts'), 'utf8')
    const projects = [...config.matchAll(/\{ name: '([a-z-]+)', testMatch:/g)].map((m) => m[1])
    expect(projects.length, 'projects read from playwright.config.ts').toBeGreaterThan(20)
    const run = new Set([...CI.matchAll(/--project=([a-z-]+)/g)].map((m) => m[1]))
    expect(projects.filter((p) => !run.has(p)), 'projects no workflow runs').toEqual([])
  })

  it('a spec that skips itself is told by CI that it is in CI', () => {
    const found: string[] = []
    let skips = 0
    for (const file of specs(join(WEB, 'e2e'))) {
      for (const { condition, variables } of skipVariables(readFileSync(file, 'utf8'))) {
        skips++
        const name = file.slice(WEB.length)
        if (variables.length === 0) found.push(`${name}: test.skip(${condition}) waits for no variable CI sets, so in CI it would pass as skipped`)
        for (const v of variables) if (!new RegExp(`\\b${v}(:|=)`).test(CI)) found.push(`${name}: no workflow sets ${v}`)
      }
    }
    expect(skips, 'top-level test.skip calls found').toBeGreaterThanOrEqual(6)
    expect(found).toEqual([])
  })

  it('reads the variable behind a constant', () => {
    expect(skipVariables("const URL = process.env.SKIRL_QUICKSTART_URL ?? ''\ntest.skip(!URL, 'why')\n")).toEqual([{ condition: "!URL, 'why'", variables: ['SKIRL_QUICKSTART_URL'] }])
    expect(skipVariables("test.skip(!dockerAvailable(), 'Docker is not available')\n")).toEqual([{ condition: "!dockerAvailable(), 'Docker is not available'", variables: [] }])
  })
})
