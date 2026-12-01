// SPDX-License-Identifier: AGPL-3.0-only

import { mkdirSync, readdirSync, readFileSync, writeFileSync } from 'node:fs'
import { dirname, join, relative } from 'node:path'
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

// Polish before 1.0.0, "Shipped files": the files in deploy/ are copied
// whole, from the repository, the install guide, Help or a topic's Send tab.
// A comment in one points to what the person has (a Help page of their own
// Skirl, by its title, or the public documentation at its address), never
// to a path in this repository, which they do not have. The same holds for
// the built-in templates: skirl template show prints one whole, comments
// and all, as a file to edit and set again, and the admin API's list of
// templates (GET /api/v1/admin/templates) carries the same text.
describe('the files people copy from deploy/, and the built-in templates', () => {
  const top = readdirSync(repo, { withFileTypes: true })
    .filter((d) => d.isDirectory() && d.name !== '.git')
    .map((d) => d.name)
  const files = (dir: string): string[] =>
    readdirSync(dir, { withFileTypes: true }).flatMap((d) => (d.isDirectory() ? files(join(dir, d.name)) : [join(dir, d.name)]))

  /** Each comment's text: what follows a # that starts the line or follows a space (not a shebang). */
  const comments = (text: string) =>
    text.split('\n').flatMap((line, i) => {
      if (i === 0 && line.startsWith('#!')) return []
      const at = line.search(/(?:^|\s)#/)
      return at < 0 ? [] : [{ line: i + 1, text: line.slice(at).replace(/^\s*#/, '') }]
    })

  /** The repository paths a comment names: a path into one of its folders, or a source or document file; never part of an address. */
  const repoPaths = (comment: string) => [
    ...[...comment.matchAll(/(?<![\w./:~$-])(\.?[\w-]+)\/[\w./-]*/g)].filter((m) => top.includes(m[1])).map((m) => m[0]),
    ...[...comment.matchAll(/(?<![\w./:~$-])[\w.-]+\.(?:md|tsx?|go|json|mjs|sql)\b/g)].map((m) => m[0]),
  ]

  it('the rule finds a repository path, and not an address, a path on the machine or a file the person makes', () => {
    for (const bad of ['(docs/specs/T1b.md, section 3)', '(web/src/topic/upgrades/wazuh.json)', 'see docs/help/upgrading.md', '(deploy/nginx, deploy/caddy)', 'in CHANGELOG.md', '(.github/workflows/ci.yml)']) {
      expect(repoPaths(bad), bad).not.toEqual([])
    }
    for (const good of [
      'the Wazuh page of Help, in your Skirl',
      'https://github.com/homelabza/skirl/blob/main/docs/install.md#cloudflare-tunnel',
      '/var/ossec/integrations/, /etc/ssl/certs/ca-certificates.crt and /opt/docker/skirl/compose.yml',
      'it runs custom-skirl.py, beside it; put this in compose.yml; ossec.conf; $dir/../logs/integrations.log',
    ]) {
      expect(repoPaths(good), good).toEqual([])
    }
  })

  it('no comment in them names a path in the repository', () => {
    const found = files(join(repo, 'deploy')).flatMap((file) =>
      comments(readFileSync(file, 'utf8')).flatMap((c) => repoPaths(c.text).map((p) => `${relative(repo, file)}:${c.line}: ${p}`)),
    )
    expect(found, 'point to a Help page by its title, or to the public documentation by its address').toEqual([])
  })

  /** A template's comments: as above, outside a | block, whose lines are the template's own text (internal/tmpl/yaml.go reads them so). */
  const templateComments = (text: string) => {
    let block = false
    const outside = text.split('\n').map((line) => {
      if (/^\S/.test(line)) block = /^[\w-]+:\s*\|/.test(line)
      return block && !/^\S/.test(line) ? '' : line
    })
    return comments(outside.join('\n'))
  }

  it('no comment in a built-in template names a path in the repository', () => {
    const dir = join(repo, 'internal', 'tmpl', 'builtin')
    const ymls = readdirSync(dir).filter((f) => f.endsWith('.yml'))
    expect(ymls.length).toBeGreaterThanOrEqual(10)
    const found = ymls.flatMap((f) =>
      templateComments(readFileSync(join(dir, f), 'utf8')).flatMap((c) => repoPaths(c.text).map((p) => `internal/tmpl/builtin/${f}:${c.line}: ${p}`)),
    )
    expect(found, 'point to a Help page by its title, as the files in deploy/ do').toEqual([])
    // A line of a | block is the template's text, not a comment: "PR #{{ .number }}" is not read as one.
    expect(templateComments('message: |\n  PR #{{ .number }} in docs/x.md\n# a comment\ntitle: x')).toEqual([{ line: 3, text: ' a comment' }])
  })
})
