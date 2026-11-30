// SPDX-License-Identifier: AGPL-3.0-only

import { mkdirSync, readFileSync, writeFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { describe, expect, it } from 'vitest'
import { DEPLOY_FILES } from '../src/setup/deployExamples.ts'
import { companionCompose } from '../src/topic/dockerCompanion.ts'

const repo = join(process.cwd(), '..')
const update = !!process.env.UPDATE_DEPLOY
const hint = 'run: cd web && npm run deploy-examples'

/** A deploy file without its leading comment lines: the configuration itself. */
const body = (text: string) =>
  text
    .split('\n')
    .filter((l, i, all) => !(l.startsWith('#') && all.slice(0, i).every((x) => x.startsWith('#'))))
    .join('\n')
    .trim()

describe('reverse-proxy examples', () => {
  it('deploy/ holds the fix table, not retyped', () => {
    for (const [path, text] of Object.entries(DEPLOY_FILES)) {
      const file = join(repo, 'deploy', path)
      if (update) {
        mkdirSync(dirname(file), { recursive: true })
        writeFileSync(file, text)
      }
      expect(readFileSync(file, 'utf8'), `deploy/${path} differs from web/src/setup/deployExamples.ts: ${hint}`).toBe(text)
    }
  })

  it('docs/reverse-proxy.md shows the same configurations', () => {
    const file = join(repo, 'docs', 'reverse-proxy.md')
    let doc = readFileSync(file, 'utf8')
    const blocks: Record<string, [string, string]> = {
      nginx: ['nginx', DEPLOY_FILES['nginx/skirl.conf']],
      caddy: ['caddy', DEPLOY_FILES['caddy/Caddyfile']],
      traefik: ['yaml', DEPLOY_FILES['traefik/skirl.yml']],
    }
    for (const [name, [lang, text]] of Object.entries(blocks)) {
      const begin = `<!-- generated:${name} -->\n`
      const end = `<!-- end:${name} -->`
      const i = doc.indexOf(begin)
      const j = doc.indexOf(end)
      expect(i >= 0 && j > i, `docs/reverse-proxy.md has no ${name} block`).toBe(true)
      const want = '```' + lang + '\n' + body(text) + '\n```\n'
      if (update) doc = doc.slice(0, i + begin.length) + want + doc.slice(j)
      else expect(doc.slice(i + begin.length, j), `docs/reverse-proxy.md's ${name} block: ${hint}`).toBe(want)
    }
    if (update) writeFileSync(file, doc)
  })

  // docs/specs/T1a.md, section 8: the install guide shows these files whole,
  // exactly as they are in deploy/ (the proxy ones made from the table above).
  it('docs/install.md shows the deploy files exactly', () => {
    const doc = readFileSync(join(repo, 'docs', 'install.md'), 'utf8')
    const shown = (path: string, file: string) => {
      const section = doc.split(`<!-- path: ${path} -->`)[1]?.split('<!-- /path -->')[0] ?? ''
      const m = new RegExp('<!-- file: ' + file.replace('.', '\\.') + ' -->\\n```[a-z]*\\n([\\s\\S]*?)\\n```').exec(section)
      return m ? m[1] + '\n' : `docs/install.md's ${path} path shows no ${file}`
    }
    for (const [path, file, deploy] of [
      ['tunnel', 'compose.yml', 'cloudflare-tunnel/compose.yml'],
      ['traefik', 'compose.yml', 'traefik/compose.yml'],
      ['caddy', 'Caddyfile', 'caddy/Caddyfile'],
      ['nginx', 'skirl.conf', 'nginx/skirl.conf'],
    ]) {
      expect(shown(path, file), `docs/install.md (${path} path) and deploy/${deploy} differ`).toBe(readFileSync(join(repo, 'deploy', deploy), 'utf8'))
    }
  })
})

// docs/specs/T1c.md, sections 5 and 6: the Docker companion's two compose
// files, as the Send tab fills them in, with example values: in deploy/
// and in the help page's steps, never retyped. (The install guide links to
// the help page: docs/specs/T2.md, no fact written twice.)
describe('the Docker companion compose files', () => {
  const example = { server: 'https://notify.example.com', topic: 'docker', token: 'tk_replace_with_your_token', username: '', events: '' }
  const files = {
    'docker-companion/compose.safer.yml': companionCompose(example, 'safer'),
    'docker-companion/compose.yml': companionCompose(example, 'simple'),
  }

  it('deploy/docker-companion/ holds them', () => {
    for (const [path, text] of Object.entries(files)) {
      const file = join(repo, 'deploy', path)
      if (update) {
        mkdirSync(dirname(file), { recursive: true })
        writeFileSync(file, text)
      }
      expect(readFileSync(file, 'utf8'), `deploy/${path} differs from src/topic/dockerCompanion.ts: ${hint}`).toBe(text)
    }
  })

  // The help page shows them in its steps, made from the same function as
  // the Send tab (tools/helpSenders.test.ts).
  it('docs/help/docker.md shows them, in the steps', () => {
    const doc = readFileSync(join(repo, 'docs/help/docker.md'), 'utf8')
    const indent = (t: string) => t.trimEnd().split('\n').map((l) => (l ? `   ${l}` : l)).join('\n')
    for (const file of Object.values(files)) expect(doc).toContain(indent(file))
  })
})
