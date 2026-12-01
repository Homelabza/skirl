// SPDX-License-Identifier: AGPL-3.0-only

// SEC3, A3: a sender's help page leads to its filled-in setup, and a
// topic's Send tab treats setting a sender up again as a case of its own.
// The revisions of a sender's files (src/topic/upgrades/; RC1 review, 9)
// are held to the files and the sender's steps; the help page's buttons,
// the Send tab's choice of sender and its note are rendered as the app
// renders them.

import { createHash } from 'node:crypto'
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createElement as h, type ReactNode } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { MemoryRouter, Route, Routes } from 'react-router'
import { describe, expect, it } from 'vitest'
import { keys } from '../src/api/queries.ts'
import type { Topic, TopicSender } from '../src/api/types.ts'
import { HelpMarkdown } from '../src/help/HelpMarkdown.tsx'
import { SetupHere } from '../src/help/SetupHere.tsx'
import { SendTab } from '../src/topic/SendTab.tsx'
import { exampleSteps } from '../src/topic/senderHelp.ts'
import { isSender, SENDERS, type SenderId, senderOfTemplate } from '../src/topic/senders.ts'
import { currentRevision, pending, type SenderUpgrades, sendersWithUpgrades, stepNumbers, stepsText, upgradesOf } from '../src/topic/upgrades.ts'
import { WAZUH_REVISION, WEBHOOKS } from '../src/topic/webhookSnippets.ts'

const ROOT = new URL('../..', import.meta.url).pathname
const read = (p: string) => readFileSync(join(ROOT, p), 'utf8')
const ORIGIN = 'https://notify.example.com'

function topic(name: string, senders: TopicSender[], over: Partial<Topic> = {}): Topic {
  return {
    name, display_name: '', visibility: 'private', retention_days: 30, created_at: 1795660000, can_read: true, can_publish: true,
    subscribed: true, unread: 0, unread_urgent: 0, last_message_time: 0, muted_until: 0, min_priority: 1, can_manage: true, senders, ...over,
  }
}
const seen = (template: string, files_revision?: number, last = 1795669999): TopicSender => ({ template, files_revision, first_at: 1795660000, last_at: last })

/** Static markup of node at the address, with the queries seeded. */
function render(node: ReactNode, at: string, seed: (qc: QueryClient) => void = () => undefined): string {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } })
  qc.setQueryData(keys.setup, { needs_admin: false, token_required: false, completed: true, base_url: ORIGIN })
  seed(qc)
  const routed = h(Routes, null, h(Route, { path: '*', element: node }))
  return renderToStaticMarkup(h(QueryClientProvider, { client: qc }, h(MemoryRouter, { initialEntries: [at] }, routed)))
}
const text = (html: string) => html.replace(/<[^>]+>/g, ' ').replace(/&#x27;|&#39;/g, "'").replace(/\s+/g, ' ')
const hrefs = (html: string) => [...html.matchAll(/href="([^"]*)"/g)].map((m) => m[1].replace(/&amp;/g, '&'))

/** A sender's files' fingerprint: the SHA-256 of their texts, in order, with the number of a REVISION line taken out. */
function fingerprint(texts: string[]): string {
  const sum = createHash('sha256')
  for (const t of texts) sum.update(t.replace(/^REVISION = \d+$/m, 'REVISION = '))
  return sum.digest('hex')
}

/**
 * The revision rule: the files' revision changes exactly when their content
 * does. Revisions go newest first, one apart, down to 2 (revision 1 was the
 * first files); each from reports_from on has the fingerprint of its files,
 * never the same as the one before it (a number never moves without the
 * files); the files now have the newest one's fingerprint (they never change
 * without the number), and their REVISION is its number. What is wrong, or
 * nothing.
 */
function revisionProblems(u: SenderUpgrades, texts: string[]): string[] {
  const out: string[] = []
  const revs = u.revisions
  const newest = revs[0]
  revs.forEach((r, i) => {
    if (r.revision !== newest.revision - i) out.push(`revision ${r.revision} is listed where ${newest.revision - i} goes: newest first, one apart`)
  })
  if (revs[revs.length - 1]?.revision !== 2) out.push('the oldest listed is not revision 2 (revision 1 was the first files, and changed nothing)')
  for (const r of revs) if (r.revision >= u.reports_from && !r.fingerprint) out.push(`revision ${r.revision} has no fingerprint`)
  for (let i = 1; i < revs.length; i++) {
    const [r, before] = [revs[i - 1], revs[i]]
    if (r.fingerprint && r.fingerprint === before.fingerprint) out.push(`revision ${r.revision} has the files of revision ${before.revision}: nothing changed, so the revision stays ${before.revision}`)
  }
  const now = fingerprint(texts)
  if (now !== newest.fingerprint) {
    out.push(`the files changed: add revision ${newest.revision + 1}, with what changed, the steps to repeat and the fingerprint ${now}, and set REVISION to ${newest.revision + 1}`)
  }
  const said = texts.flatMap((t) => [...t.matchAll(/^REVISION = (\d+)$/gm)].map((m) => Number(m[1])))
  if (said.length !== 1 || said[0] !== newest.revision) out.push(`REVISION is ${said.join(' and ') || 'missing'}, not the newest revision, ${newest.revision}`)
  return out
}

describe('the revisions of a sender’s files, as data', () => {
  const ids = sendersWithUpgrades()

  it('has a file for Wazuh, and only for senders', () => {
    expect(ids).toContain('wazuh')
    for (const id of ids) expect(isSender(id), `src/topic/upgrades/${id}.json: no sender ${id}`).toBe(true)
  })

  for (const id of ids) {
    const u = upgradesOf(id as SenderId)
    if (!u) continue

    it(`${id}: every revision names steps the sender has, with a token and without`, () => {
      expect(u.revisions.length).toBeGreaterThan(0)
      const hook = WEBHOOKS.find((w) => w.id === id)
      for (const token of ['tk_replace_with_your_token', 'tk_••••••••••••']) {
        const r = hook ? hook.render({ server: ORIGIN, topic: 'x', token, username: 'u', events: '' }) : exampleSteps(id as SenderId).r
        for (const x of u.revisions) expect(stepNumbers(r, x.repeat), `revision ${x.revision}: ${x.repeat.join(', ')}`).toHaveLength(x.repeat.length)
      }
      expect(u.revisions.map((r) => r.revision)).toContain(u.reports_from)
    })

    it(`${id}: its revision changes exactly when its files do`, () => {
      expect(revisionProblems(u, u.files.map(read)), `src/topic/upgrades/${id}.json and ${u.files.join(' and ')}`).toEqual([])
    })
  }

  it('the rule fails for files changed without a new revision, a revision whose files did not change, and a REVISION that is not the newest', () => {
    const u = upgradesOf('wazuh')
    if (!u) throw new Error('no wazuh')
    const files = u.files.map(read)
    const cur = currentRevision(u)
    const bump = (t: string, n: number) => t.replace(/^REVISION = \d+$/m, `REVISION = ${n}`)
    const next = (fp: string) => ({ ...u, revisions: [{ revision: cur + 1, fingerprint: fp, changed: 'x', repeat: [] }, ...u.revisions] })
    // A change, even to a comment, and no new revision.
    const changed = [files[0], `${files[1]}# a comment\n`]
    expect(revisionProblems(u, changed).join('\n')).toContain(`the files changed: add revision ${cur + 1}`)
    // The number moved, the files did not.
    expect(revisionProblems(next(fingerprint(files)), [files[0], bump(files[1], cur + 1)]).join('\n')).toContain(`revision ${cur + 1} has the files of revision ${cur}: nothing changed, so the revision stays ${cur}`)
    // A new revision, but REVISION left as it was, or moved without one.
    expect(revisionProblems(next(fingerprint(changed)), changed).join('\n')).toContain(`REVISION is ${cur}, not the newest revision, ${cur + 1}`)
    expect(revisionProblems(u, [files[0], bump(files[1], cur + 1)]).join('\n')).toContain(`REVISION is ${cur + 1}, not the newest revision, ${cur}`)
    // A new revision with its fingerprint, and REVISION moved with it: right.
    expect(revisionProblems(next(fingerprint(changed)), [changed[0], bump(changed[1], cur + 1)])).toEqual([])
    // Going back to an older revision's files is a change too, so a new revision.
    const six = next(fingerprint(changed))
    expect(revisionProblems(six, [files[0], bump(files[1], cur + 1)]).join('\n')).toContain(`the files changed: add revision ${cur + 2}`)
    const seven = { ...six, revisions: [{ revision: cur + 2, fingerprint: fingerprint(files), changed: 'y', repeat: [] }, ...six.revisions] }
    expect(revisionProblems(seven, [files[0], bump(files[1], cur + 2)])).toEqual([])
    // Numbers one apart, newest first, each from reports_from on with its fingerprint.
    expect(revisionProblems({ ...u, revisions: [u.revisions[0], ...u.revisions.slice(2)] }, files).join('\n')).toContain('newest first, one apart')
    expect(revisionProblems({ ...u, revisions: [{ ...u.revisions[0], fingerprint: undefined }, ...u.revisions.slice(1)] }, files).join('\n')).toContain(`revision ${cur} has no fingerprint`)
  })

  it('wazuh: the files are revision 7, revision 5 was the first to say so, and the steps of 4, 5, 6 and 7 are as they were', () => {
    const u = upgradesOf('wazuh')
    if (!u) throw new Error('no wazuh')
    // The files 1.0.0-test.13 installed are revision 5 (internal/api/senders.go); 1.0.0-rc.3's are 6, 1.0.0-rc.4's 7.
    expect(currentRevision(u)).toBe(7)
    expect(u.reports_from).toBe(5)
    expect(WAZUH_REVISION, 'the steps show the files’ own REVISION').toBe(currentRevision(u))
    const { r } = exampleSteps('wazuh')
    const steps = (v: number) => stepsText(stepNumbers(r, u.revisions.find((x) => x.revision === v)?.repeat ?? []))
    // Revision 4 (COMP1): the files, then configure (and the restart it needs), the setup check and the connection check.
    expect(steps(4)).toBe('steps 1 to 6')
    // Revision 5 (COMP2, COMP3): the files, then both checks.
    expect(steps(5)).toBe('steps 1, 2, 5 and 6')
    // Revision 6 (polish before 1.0.0): words only, so the files and their owner; ossec.conf and the manager are kept.
    expect(steps(6)).toBe('steps 1 and 2')
    // Revision 7 (RC4): the setup check reads the logs Wazuh rotated, so the files, their owner and that check again.
    expect(steps(7)).toBe('steps 1, 2 and 5')
    for (const v of [6, 7]) expect(u.revisions.find((x) => x.revision === v)?.changed).toMatch(/ossec\.conf's block, its token and the running manager are kept: no configure step, no restart\.$/)
  })

  it('says what is after the files’ revision, and the steps of those together', () => {
    expect(stepsText([3])).toBe('step 3')
    expect(stepsText([1, 2])).toBe('steps 1 and 2')
    expect(stepsText([1, 2, 3])).toBe('steps 1 to 3')
    const u = upgradesOf('wazuh')
    if (!u) throw new Error('no wazuh')
    expect(pending(u, 7)).toEqual({ known: true, current: 7, after: [], repeat: [] })
    const six = pending(u, 6)
    expect([six.known, six.after.map((x) => x.revision)]).toEqual([true, [7]])
    expect(six.repeat.sort()).toEqual(['check-setup', 'install', 'owner'])
    const five = pending(u, 5)
    expect([five.known, five.after.map((x) => x.revision)]).toEqual([true, [7, 6]])
    expect(five.repeat.sort()).toEqual(['check-setup', 'install', 'owner'])
    const four = pending(u, 4)
    expect([four.known, four.after.map((x) => x.revision)]).toEqual([true, [7, 6, 5]])
    expect(four.repeat.sort()).toEqual(['check-connection', 'check-setup', 'install', 'owner'])
    const three = pending(u, 3)
    expect(three.after.map((x) => x.revision)).toEqual([7, 6, 5, 4])
    expect(three.repeat.sort()).toEqual(['check-connection', 'check-setup', 'configure', 'install', 'owner', 'restart'])
    for (const v of [undefined, 0, -1, 1.5, 8, 9999, Number.NaN]) {
      const p = pending(u, v)
      expect([p.known, p.after.map((x) => x.revision)], String(v)).toEqual([false, [7, 6, 5, 4, 3, 2]])
    }
    expect(pending(u, 1).after.map((x) => x.revision)).toEqual([7, 6, 5, 4, 3, 2])
  })
})

describe('a sender’s help page leads to its filled-in setup', () => {
  const topics = [
    topic('wazuh', [seen('wazuh', 5)]),
    topic('wazuh-lab', [seen('wazuh', undefined, 1795600000), seen('generic')]),
    topic('read-only', [seen('wazuh')], { can_publish: false }),
    topic('git', [seen('gitea')]),
  ]
  const seed = (qc: QueryClient) => qc.setQueryData(keys.topics, topics)

  it('has Set this up for every sender, and Open your setup for each topic it sends to that this person may send to', () => {
    for (const s of SENDERS) {
      const html = render(h(SetupHere, { id: s.id }), `/help/${s.id}`, seed)
      const want = [`/connect?sender=${s.id}`]
      if (s.id === 'wazuh') want.push('/topics/wazuh?tab=send&sender=wazuh', '/topics/wazuh-lab?tab=send&sender=wazuh')
      if (s.id === 'webhook') want.push('/topics/wazuh-lab?tab=send&sender=webhook')
      if (s.id === 'gitea') want.push('/topics/git?tab=send&sender=gitea')
      expect(hrefs(html), s.id).toEqual(want)
      expect(text(html)).toContain('Set this up')
      expect(text(html), s.id).toMatch(/there (?:is|are) filled in with this server’s address, the topic and (?:the token|your user name)\./)
    }
  })

  it('shows the buttons in place of the page’s setup text, which GitHub shows', () => {
    const md = read('docs/help/wazuh.md')
    const html = render(h(HelpMarkdown, { page: 'wazuh', text: md }), '/help/wazuh', seed)
    expect(hrefs(html).slice(0, 3)).toEqual(['/help/wazuh', '/connect?sender=wazuh', '/topics/wazuh?tab=send&sender=wazuh'])
    expect(text(html)).not.toContain('walks you through it')
    expect(md).toContain('walks you through it')
    // The heading comes first, then the buttons, then the rest of the page.
    expect(html.indexOf('<h1')).toBeLessThan(html.indexOf('Set this up'))
    expect(html.indexOf('Set this up')).toBeLessThan(html.indexOf('Each Wazuh alert'))
  })

  it('knows a sender by its template, and the ones that name none never', () => {
    expect(senderOfTemplate('wazuh')).toBe('wazuh')
    expect(senderOfTemplate('gitea')).toBe('gitea')
    expect(senderOfTemplate('generic')).toBe('webhook')
    expect(senderOfTemplate('uptime-from-capture')).toBe('webhook')
    expect(senderOfTemplate('slack')).toBe('slack')
  })
})

describe('the Send tab sets a connected sender up again', () => {
  const tab = (t: Topic, at = `/topics/${t.name}?tab=send`) =>
    render(h(SendTab, { topic: t, username: 'ops', admin: true, asked: new URL(at, ORIGIN).searchParams.get('sender') }), at, (qc) =>
      qc.setQueryData(keys.topic(t.name), t),
    )
  const pressed = (html: string) => [...html.matchAll(/aria-pressed="true"[^>]*>([^<]+)</g)].map((m) => m[1])

  it('picks the sender in the address, else the one that sent last, else curl', () => {
    const t = topic('wazuh', [seen('generic', undefined, 100), seen('wazuh', undefined, 200)])
    expect(pressed(tab(t))).toEqual(['Wazuh'])
    expect(pressed(tab(t, '/topics/wazuh?tab=send&sender=grafana'))).toEqual(['Grafana'])
    expect(pressed(tab(t, '/topics/wazuh?tab=send&sender=nothing'))).toEqual(['Wazuh'])
    expect(pressed(tab(topic('plain', [])))).toEqual(['curl'])
  })

  it('says it already sends here, which revision its files are, and the steps to repeat unless they are the current one', () => {
    const page = (files?: number) => text(tab(topic('wazuh', [seen('wazuh', files)])))
    // The current files: those the Send tab shows.
    const current = page(7)
    expect(current).toContain('Wazuh already sends to this topic')
    expect(current).toContain('Its files are revision 7, the current one: nothing to repeat.')
    expect(current).not.toContain('Repeat')
    expect(current).not.toMatch(/repeat steps|install them|Revision \d/)
    // Revision 6 (1.0.0-rc.3): the files, their owner and the setup check again, the rest kept.
    const six = page(6)
    expect(six).toContain('Its files are revision 6; the current ones are revision 7. What changed since:')
    expect(six).toContain('Revision 7: The setup check finds the integrator')
    expect(six).toContain('no configure step, no restart.')
    expect(six).toContain('To bring them to revision 7, repeat steps 1, 2 and 5.')
    expect(six).not.toContain('Revision 6:')
    // Revision 5 (1.0.0-test.13 to 1.0.0-rc.2): the same steps cover 6 and 7.
    const five = page(5)
    expect(five).toContain('Its files are revision 5; the current ones are revision 7. What changed since:')
    expect(five).toContain('Revision 7: ')
    expect(five).toContain('Revision 6: Words only:')
    expect(five).toContain('To bring them to revision 7, repeat steps 1, 2 and 5.')
    expect(five).not.toContain('Revision 5:')
    // Older files: what changed since, and the steps of those together.
    const old = page(4)
    expect(old).toContain('Its files are revision 4; the current ones are revision 7. What changed since:')
    expect(old).toContain('Revision 5: Each delivery ends within its time')
    expect(old).toContain('To bring them to revision 7, repeat steps 1, 2, 5 and 6.')
    expect(old).not.toContain('Revision 4:')
    const older = page(3)
    expect(older).toContain('Revision 5: ')
    expect(older).toContain('Revision 4: The configure step, run as root')
    expect(older).toContain('To bring them to revision 7, repeat steps 1 to 6.')
    expect(older).not.toContain('Revision 3:')
    // Files that say nothing: older than revision 5, and every revision.
    const unknown = page(undefined)
    expect(unknown).toContain('Its files do not say which revision they are, so they are older than revision 5, the first to say.')
    for (const v of [7, 6, 5, 4, 3, 2]) expect(unknown).toContain(`Revision ${v}: `)
    expect(unknown).toContain('To bring them to revision 7, repeat steps 1 to 6.')
    // A revision this Skirl does not have.
    const newer = page(8)
    expect(newer).toContain('Its files say revision 8, which this Skirl does not have (its own are revision 7), so every revision is listed:')
    expect(newer).toContain('To bring them to revision 7, repeat steps 1 to 6.')
    // No build's name, ever.
    for (const v of [7, 6, 5, 4, 3, undefined, 8]) expect(page(v)).not.toMatch(/\d+\.\d+\.\d+|test\.\d/)
    // A sender with no files of Skirl's says only that it sends here; one that does not send here, nothing.
    const g = text(tab(topic('grafana', [seen('grafana')])))
    expect(g).toContain('Grafana already sends to this topic')
    expect(g).not.toContain('revision')
    expect(text(tab(topic('plain', [])))).not.toContain('already sends to this topic')
  })
})
