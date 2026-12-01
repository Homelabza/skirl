// SPDX-License-Identifier: AGPL-3.0-only

// docs/specs/T2.md, sections 2 and 5: every sender has a help page, its
// steps are the same text the app shows, made here from the same source
// (src/topic/snippets.ts and webhookSnippets.ts) with the help pages'
// example values, and its events table names every event of its template
// with the template's own label and default. After changing a sender's
// steps: cd web && npm run help-senders

import { existsSync, readFileSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'
import { describe, expect, it } from 'vitest'
import { DOCKER_EVENT_GROUPS } from '../src/topic/dockerCompanion.ts'
import { EXAMPLE_PARAMS, exampleSteps, setupMarkdown, upgradesMarkdown } from '../src/topic/senderHelp.ts'
import { SENDERS } from '../src/topic/senders.ts'
import { type Field, numberedSteps, type Rendered } from '../src/topic/snippets.ts'
import { WEBHOOKS } from '../src/topic/webhookSnippets.ts'

const ROOT = new URL('../..', import.meta.url).pathname
const HELP = join(ROOT, 'docs/help')
const update = !!process.env.UPDATE_HELP
const hint = 'run: cd web && npm run help-senders'

const fields = (fs: Field[], indent: string) => fs.map((f) => `${indent}- **${f.label}**: ${f.mono ? `\`${f.value}\`` : f.value}`).join('\n')

const fence = (language: string, text: string, indent: string) => [`${indent}\`\`\`${language}`, ...text.split('\n').map((l) => (l ? indent + l : l)), `${indent}\`\`\``].join('\n')

/** A sender's steps as Markdown: what the app shows, in the same order. */
export function stepsMarkdown(intro: string, r: Rendered): string {
  const out = [intro, '']
  if (r.kind === 'code') out.push(fence(r.language, r.text, ''), '')
  else if (r.kind === 'fields') out.push(fields(r.fields, ''), '')
  else {
    // An alternative is a paragraph of the step it is drawn under, with no number of its own.
    for (const { n, step, alternatives } of numberedSteps(r.steps)) {
      for (const s of [step, ...alternatives]) {
        out.push(s.alternative ? `   ${s.text}` : `${n}. ${s.text}`)
        if (s.fields) out.push('', fields(s.fields, '   '))
        if (s.code) out.push('', fence(s.code.language, s.code.text, '   '))
        if (s.prints) out.push('', fence('text', s.prints, '   '))
        out.push('')
      }
    }
  }
  return out.join('\n')
}

const BEGIN = '<!-- generated:steps -->\n'
const END = '<!-- end:steps -->'

/** The text between a generated block's markers, or null when the page has none. */
function block(doc: string, name: string): string | null {
  const i = doc.indexOf(`<!-- generated:${name} -->\n`)
  const j = doc.indexOf(`<!-- end:${name} -->`)
  return i >= 0 && j > i ? doc.slice(i + `<!-- generated:${name} -->\n`.length, j) : null
}

/** doc with a generated block's text replaced (it must have the markers). */
function rewrite(doc: string, name: string, text: string): string {
  const begin = `<!-- generated:${name} -->\n`
  const i = doc.indexOf(begin)
  return doc.slice(0, i + begin.length) + text + doc.slice(doc.indexOf(`<!-- end:${name} -->`))
}

describe('sender help pages', () => {
  for (const s of SENDERS) {
    it(`${s.id}: the page has the steps the app shows`, () => {
      const file = join(HELP, `${s.id}.md`)
      expect(existsSync(file), `docs/help/${s.id}.md: every sender has a help page`).toBe(true)
      let doc = readFileSync(file, 'utf8')
      expect(doc.split('\n')[0], `docs/help/${s.id}.md starts with its title`).toMatch(/^# \S/)
      const i = doc.indexOf(BEGIN)
      const j = doc.indexOf(END)
      expect(i >= 0 && j > i, `docs/help/${s.id}.md has no ${BEGIN.trim()} … ${END} block`).toBe(true)
      const { intro, r } = exampleSteps(s.id)
      const want = stepsMarkdown(intro, r)
      if (update) {
        doc = doc.slice(0, i + BEGIN.length) + want + doc.slice(j)
        writeFileSync(file, doc)
      }
      expect(doc.slice(i + BEGIN.length, doc.indexOf(END)), `docs/help/${s.id}.md's steps differ from the app's: ${hint}`).toBe(want)
    })

    // SEC3, A3: the page opens with where to do it, marks its steps as the
    // general version, and says what to repeat after an upgrade.
    it(`${s.id}: opens with where to set it up, and its steps are the general version`, () => {
      const file = join(HELP, `${s.id}.md`)
      let doc = readFileSync(file, 'utf8')
      expect(doc.split('\n').slice(1, 3), `docs/help/${s.id}.md: the setup block right after the title`).toEqual(['', '<!-- generated:setup -->'])
      if (update) writeFileSync(file, (doc = rewrite(doc, 'setup', setupMarkdown(s.id))))
      expect(block(doc, 'setup'), `docs/help/${s.id}.md's setup block: ${hint}`).toBe(setupMarkdown(s.id))
      const general = doc.split('\n## Setting it up\n\n')[1]?.split('\n')[0] ?? ''
      expect(general, `docs/help/${s.id}.md: Setting it up starts with **The general version**`).toMatch(/^\*\*The general version\*\*, with example values/)
      expect(general).toContain(`the topic \`${s.suggest}\``)
      const upgrades = upgradesMarkdown(s.id)
      if (!upgrades) {
        expect(block(doc, 'upgrades'), `docs/help/${s.id}.md: no release changed its files`).toBeNull()
        return
      }
      expect(block(doc, 'upgrades'), `docs/help/${s.id}.md: add <!-- generated:upgrades --> and <!-- end:upgrades --> where After an upgrade goes`).not.toBeNull()
      if (update) writeFileSync(file, (doc = rewrite(doc, 'upgrades', upgrades)))
      expect(block(doc, 'upgrades'), `docs/help/${s.id}.md's After an upgrade: ${hint}`).toBe(upgrades)
    })
  }
})

// RC1, last pass, 4: a sender's page uses one example topic, its own (the
// sender's suggest, which its generated steps use), everywhere: in the prose,
// the tables, every command and every output. Each place a page names a
// topic: an address on the example server (its first path segment, or the
// one after /topics/; other hosts are the tools' own links), "the topic `x`"
// (or 'x', "x", called or named `x`), a **Topic**: `x` field, "topic": "x"
// in JSON, ?topic=x, and "the topic x": in what a command prints (a ```text
// block) at the end of a sentence or line, in prose when x is one of the
// senders' example topics (a sentence copied from another page), so "the
// topic name" is never one.
const EXAMPLE_HOST = new URL(EXAMPLE_PARAMS('').server).host.replace(/\./g, '\\.')
const TOPIC_AT = [
  new RegExp(`${EXAMPLE_HOST}(?::\\d+)?/(?:topics/)?([A-Za-z0-9_-]+)`, 'g'),
  /\btopic(?: called| named)? [`'"]([A-Za-z0-9_-]+)[`'"]/gi,
  /\*\*(?:[\w ]+ )?Topic\*\*: `([A-Za-z0-9_-]+)`/g,
  /"topic": ?"([A-Za-z0-9_-]+)"/g,
  /[?&]topic=([A-Za-z0-9_-]+)/g,
]
const TOPIC_PRINTED = /\bthe topic ([a-z0-9][a-z0-9_-]*)(?=$|[.,;)])/g
const TOPIC_BARE = /\btopics? ([a-z0-9][a-z0-9_-]*)\b/g
const SUGGESTED = new Set(SENDERS.map((s) => s.suggest))
/** First path segments of the example server that are not topics (internal/api/topics.go). */
const NOT_TOPICS = new Set(['v1', 'api'])

/** Each example topic a page names, with the lines it is on. */
export function exampleTopics(md: string): Map<string, number[]> {
  const found = new Map<string, number[]>()
  let fence: string | null = null
  md.split('\n').forEach((line, i) => {
    const f = /^\s*```(\S*)/.exec(line)
    if (f) fence = fence === null ? f[1] : null
    const names = new Set<string>()
    for (const re of fence === 'text' ? [...TOPIC_AT, TOPIC_PRINTED] : TOPIC_AT) {
      for (const m of line.matchAll(re)) if (!NOT_TOPICS.has(m[1])) names.add(m[1])
    }
    for (const m of line.matchAll(TOPIC_BARE)) if (SUGGESTED.has(m[1])) names.add(m[1])
    for (const t of names) found.set(t, [...(found.get(t) ?? []), i + 1])
  })
  return found
}

/**
 * The pages that truly need a second example topic, and why. None does:
 * Slack and Discord share `chat`, but each page uses it alone.
 */
const SECOND_TOPIC: Partial<Record<string, { topic: string; why: string }>> = {}

describe('one example topic on each sender page', () => {
  it('finds a topic in each form a page names one', () => {
    const md = [
      'curl https://notify.example.com/backups -d hi',
      '"ntfys://tk_x@notify.example.com:8443/apprise"',
      'with the topic `alerts` and the topic called `uptime`',
      "WARNING - Failed to send ntfy notification to topic 'home': unauthorized",
      '- **ntfy Topic**: `chat`',
      '{"topic":"scripts","message":"x"}',
      'https://notify.example.com/topics/github?tab=send and /publish?topic=gitea',
      '```text',
      'Skirl: https://notify.example.com answers; messages go to the topic docker',
      '```',
      'curl https://notify.example.com/v1/health; the topic name, misspelled; the topic, or another; the topic is wazuh.',
      'Copied from another page: send it to the topic webhooks first.',
    ].join('\n')
    expect(Object.fromEntries(exampleTopics(md))).toEqual({
      backups: [1],
      apprise: [2],
      alerts: [3],
      uptime: [3],
      home: [4],
      chat: [5],
      scripts: [6],
      github: [7],
      gitea: [7],
      docker: [9],
      webhooks: [12],
    })
  })

  for (const s of SENDERS) {
    it(`${s.id}: the page and its generated parts name the topic ${s.suggest} alone`, () => {
      const allowed = new Set([s.suggest, ...(SECOND_TOPIC[s.id] ? [SECOND_TOPIC[s.id]?.topic] : [])])
      const { intro, r } = exampleSteps(s.id)
      const generated = [stepsMarkdown(intro, r), setupMarkdown(s.id), upgradesMarkdown(s.id)].join('\n')
      expect([...exampleTopics(generated).keys()], `${s.id}: the steps the app shows`).toEqual([s.suggest])
      const page = exampleTopics(readFileSync(join(HELP, `${s.id}.md`), 'utf8'))
      expect(page.has(s.suggest), `docs/help/${s.id}.md names its own topic ${s.suggest}`).toBe(true)
      const others = [...page].filter(([t]) => !allowed.has(t)).map(([t, lines]) => `${t} (line ${lines.join(', ')})`)
      expect(others, `docs/help/${s.id}.md: every example uses the topic ${s.suggest}, as its steps do`).toEqual([])
    })
  }

  it('names a second topic only for a page that has one', () => {
    for (const [id, second] of Object.entries(SECOND_TOPIC)) {
      expect(exampleTopics(readFileSync(join(HELP, `${id}.md`), 'utf8')).has(second?.topic ?? ''), `docs/help/${id}.md no longer needs ${second?.topic}`).toBe(true)
    }
  })
})

/** A built-in template's events, as its YAML lists them (one flow mapping a line). */
function templateEvents(name: string): { id: string; label: string; default: boolean }[] {
  const yml = readFileSync(join(ROOT, 'internal/tmpl/builtin', `${name}.yml`), 'utf8')
  return [...yml.matchAll(/^ {2}- \{id: ([a-z0-9_]+), +label: "([^"]+)", +default: (true|false)\}\s*$/gm)].map((m) => ({ id: m[1], label: m[2], default: m[3] === 'true' }))
}

/** The rows of a page's events tables: | Event | On at first | What it means |. */
function eventRows(md: string): { label: string; on: string }[] {
  const rows: { label: string; on: string }[] = []
  let inTable = false
  for (const line of md.split('\n')) {
    if (/^\| *Event *\| *On at first *\|/.test(line)) {
      inTable = true
      continue
    }
    if (!inTable) continue
    if (/^\|[-| :]+\|$/.test(line.trim())) continue
    if (!line.startsWith('|')) {
      inTable = false
      continue
    }
    const cells = line.split('|').slice(1, -1).map((c) => c.trim())
    rows.push({ label: cells[0].replace(/\*\*/g, ''), on: cells[1] })
  }
  return rows
}

describe('events on sender help pages', () => {
  for (const hook of WEBHOOKS.filter((h) => h.template !== 'generic')) {
    const events = templateEvents(hook.template)
    if (events.length === 0) continue
    it(`${hook.id}: every event of the ${hook.template} template, with its label and default`, () => {
      const rows = eventRows(readFileSync(join(HELP, `${hook.id}.md`), 'utf8'))
      expect(rows.map((r) => r.label), `docs/help/${hook.id}.md: an events table (| Event | On at first | What it means |) with each event once`).toEqual(events.map((e) => e.label))
      expect(rows.map((r) => r.on)).toEqual(events.map((e) => (e.default ? 'Yes' : 'No')))
    })
  }

  it('docker: the tables are Problems, then Activity, as the tick boxes are', () => {
    const md = readFileSync(join(HELP, 'docker.md'), 'utf8')
    const events = templateEvents('docker')
    for (const g of DOCKER_EVENT_GROUPS) {
      const part = md.split(`### ${g.label}\n`)[1]?.split(/\n#{2,3} /)[0] ?? ''
      expect(eventRows(part).map((r) => r.label), `docs/help/docker.md: ### ${g.label}`).toEqual(g.events.map((id) => events.find((e) => e.id === id)?.label))
    }
  })

  it('reads the templates’ events', () => {
    expect(templateEvents('docker').map((e) => e.id)).toContain('restarted')
    expect(templateEvents('github').length).toBeGreaterThan(3)
  })
})
