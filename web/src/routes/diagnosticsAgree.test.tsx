// SPDX-License-Identifier: AGPL-3.0-only

import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { MemoryRouter } from 'react-router'
import { afterAll, beforeAll, describe, expect, it, vi } from 'vitest'
import { Overview } from '../admin/Overview.tsx'
import STATES from '../api/fixtures/diagnosticsStates.json'
import { manageKeys } from '../api/manage.ts'
import { keys } from '../api/queries.ts'
import { adminKeys } from '../api/setup.ts'
import type { AdminDevices, CheckStatus, DiagnosticsState, Overview as OverviewData, RecentDelivery, ServerCheck, SetupState } from '../api/types.ts'
import { ATTENTION } from '../push/deviceStatus.ts'
import type { CheckId, Result } from '../setup/checks.ts'
import type { Connection } from '../setup/run.ts'
import { type CardId, SERVER_CHECKS } from '../setup/serverChecks.ts'
import { DATA_FOLDER_OPEN, SERVER_TITLES } from '../setup/titles.ts'
import { useAdminCount } from '../setup/useAdminCount.ts'
import { all, type El, first, hasClass, parse, text } from '../test/html.ts'
import { Diagnostics } from './Diagnostics.tsx'

// RC1, the owner's review of PR #31, the third time this page disagreed
// with itself: its cards showed the run the wizard stored while the lists
// below them showed the admin receiving and five deliveries. Earlier tests
// compared only Diagnostics' headline with Overview's line, from hand-made
// answers that could not disagree with lists they left empty, and the e2e
// runs opened the page on a fresh server, where the stored run and the
// lists still matched. Here each scene's answers are the server's own
// (internal/api/diagnostics_agree_test.go stores a run, then changes what
// Skirl holds, and writes them), each put in every state of the checks it
// does not reach, and the page, Overview and the Admin count are rendered
// and read as a person reads them. Any two places that say different
// things fail: the cards' titles, counts and icons, the check lines behind
// them, the device list, Recent deliveries, the headline, Overview's line
// (its icon and mark too: the polish list before 1.0.0 found a person not
// receiving a red cross there and an amber triangle on the Devices card)
// and figures, and the Admin count.

type Scene = { name: string; now: number; diagnostics: DiagnosticsState; devices: AdminDevices; recent: RecentDelivery[]; overview: Partial<OverviewData> }
type Case = Scene & { conn: Connection | null; https: boolean; devicesUnread?: boolean; recentUnread?: boolean }

const SCENES = (STATES as unknown as { scenes: Scene[] }).scenes
const CARDS: CardId[] = ['database', 'https', 'live', 'push', 'devices', 'deliveries']
const LABELS: Record<string, CardId> = { Database: 'database', HTTPS: 'https', 'Live connection': 'live', Push: 'push', Devices: 'devices', Deliveries: 'deliveries' }
const SERVER_IDS = Object.keys(SERVER_CHECKS)

const result = (id: CheckId, status: Result['status'] = 'pass', found = 'Fine.'): Result => ({ id, status, found })
const BROWSER: CheckId[] = ['https', 'address', 'host', 'scheme', 'visitor-address', 'websocket', 'stream']
const connection = (bad: CheckId[] = []): Connection => ({
  results: BROWSER.map((id) => result(id, bad.includes(id) ? 'fail' : 'pass')),
  proxy: 'nginx',
  probe: null,
  clock: result('clock', bad.includes('clock') ? 'fail' : 'pass'),
})

const withChecks = (s: Scene, change: (c: ServerCheck) => ServerCheck): Scene => ({
  ...s,
  diagnostics: { ...s.diagnostics, last: s.diagnostics.last && { ...s.diagnostics.last, checks: s.diagnostics.last.checks.map(change) } },
})
const failing = (id: ServerCheck['id'], found: string) => (c: ServerCheck) => (c.id === id ? { id, status: 'fail' as const, found, means: 'It cannot be checked.' } : c)

function cases(): [string, Case][] {
  const base = (s: Scene, extra: Partial<Case> = {}): Case => ({ ...s, conn: connection(), https: true, ...extra })
  const out: [string, Case][] = SCENES.map((s) => [s.name, base(s)])
  const walk = SCENES[1]
  const run = (at: number | null, running: boolean): Scene => ({ ...walk, diagnostics: { last: at === null ? null : { ...walk.diagnostics.last!, at }, running } })
  out.push(
    ['the connection checks still running', base(walk, { conn: null })],
    ['the connection checks failing', base(walk, { conn: connection(['scheme', 'websocket', 'clock']) })],
    ['a page on plain HTTP', base(walk, { https: false, conn: connection(['https']) })],
    ['the database cannot be written', base(withChecks(walk, failing('database', 'Writing to the SQLite database at skirl.db failed.')))],
    [
      'the device list cannot be read',
      base(withChecks(withChecks(walk, failing('devices', 'The device list could not be read.')), failing('device-sign-ins', 'The device list could not be read.')), {
        devicesUnread: true,
      }),
    ],
    ['the delivery log cannot be read', base(withChecks(walk, failing('deliveries', 'The delivery log could not be read.')), { recentUnread: true })],
    ['a run older than half an hour, checked again', base(run(walk.now - 3600, true))],
    ['a run older than half an hour', base(run(walk.now - 3600, false))],
    ['no run yet, one under way', base(run(null, true))],
    ['no run yet', base(run(null, false))],
  )
  return out
}

const SETUP: SetupState = {
  needs_admin: false,
  token_required: false,
  completed: true,
  step: 3,
  settings: {
    base_url: { value: 'https://notify.example.com', locked: false },
    proxy_enabled: { value: false, locked: false },
    proxy_trusted: { value: [], locked: false },
    skipped: [],
    completed_at: 1,
  },
}

function Count() {
  return <output className="admin-count">{useAdminCount(true)}</output>
}

type Line = { check: string; status: string; title: string; found: string }
type Row = { person: string; device: boolean; label: string; status: string; marks: string; texts: string }
type Places = {
  headline: string
  checked: string
  cards: Record<CardId, { icon: string; problem: boolean; title: string; sub: string; whatToDo: boolean }>
  lines: Record<CardId, Line[]>
  header: string
  rows: Row[]
  recent: { at: number; sentence: string }[]
  overview: string
  overviewLook: { icon: string; problem: boolean }
  figures: Record<string, { title: string; sub: string }>
  count: number
}

function render(c: Case): Places {
  vi.setSystemTime(c.now * 1000)
  Object.assign(globalThis, { window: { location: { protocol: c.https ? 'https:' : 'http:', hostname: 'notify.example.com', origin: 'https://notify.example.com' } } })
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } })
  qc.setQueryData(adminKeys.diagnostics, c.diagnostics)
  if (!c.devicesUnread) qc.setQueryData(adminKeys.devices, c.devices)
  if (!c.recentUnread) qc.setQueryData(adminKeys.recent, c.recent)
  qc.setQueryData(manageKeys.overview, { version: '1.0.0', commit: '', built_at: '', started_at: 0, uptime_seconds: 60, database_bytes: 1, ...c.overview })
  qc.setQueryData(keys.setup, SETUP)
  const html = (node: ReactNode) =>
    parse(
      renderToStaticMarkup(
        <QueryClientProvider client={qc}>
          <MemoryRouter>{node}</MemoryRouter>
        </QueryClientProvider>,
      ),
    )
  // Each card opened in turn, as What to do opens it, a passing one too.
  const opened = CARDS.map((id) => [id, html(<Diagnostics conn={c.conn} open={id} />)] as const)
  const page = opened[0][1]
  const cards = {} as Places['cards']
  for (const el of all(page, hasClass('diag-card'))) {
    const label = first(el, hasClass('diag-card-label'))
    const icon = first(label ?? el, hasClass('status-icon'))?.attrs.class.match(/status-(ok|warning|failed)/)?.[1] ?? 'running'
    // "Hide" on the card that is open.
    const button = first(el, (e) => e.tag === 'button' && (text(e) === 'What to do' || text(e) === 'Hide'))
    cards[LABELS[text(label)]] = { icon, problem: hasClass('is-problem')(el), title: text(first(el, hasClass('diag-card-title'))), sub: text(first(el, hasClass('diag-card-sub'))), whatToDo: !!button }
  }
  const lines = {} as Places['lines']
  for (const [id, h] of opened) {
    lines[id] = all(first(h, hasClass('diag-detail')) ?? h, hasClass('check-line')).map((l) => ({
      check: l.attrs['data-check'] ?? '',
      status: l.attrs['data-status'] ?? '',
      title: text(first(l, hasClass('check-line-title'))),
      found: text(first(l, hasClass('check-line-found'))),
    }))
  }
  const table = first(page, (e) => e.attrs['aria-labelledby'] === 'devices-h')
  const cell = (tr: El, label: string) => first(tr, (e) => e.tag === 'td' && e.attrs['data-label'] === label)
  const rows = all(first(table ?? page, (e) => e.tag === 'tbody') ?? { tag: 'none', attrs: {}, children: [] }, (e) => e.tag === 'tr').map((tr) => ({
    person: text(cell(tr, 'Person')),
    device: !!first(cell(tr, 'Skirl build')!, hasClass('mono')),
    label: text(cell(tr, 'Device')),
    status: text(first(tr, hasClass('device-status-label'))),
    marks: text(cell(tr, 'Skirl build')),
    texts: text(cell(tr, 'Status')),
  }))
  const recent = all(page, hasClass('recent-item')).map((li) => {
    const t = first(li, (e) => e.tag === 'time')!
    const spans = li.children.filter((x): x is El => typeof x !== 'string' && x.tag === 'span')
    return { at: Date.parse(t.attrs.datetime ?? t.attrs.dateTime) / 1000, sentence: text(spans[spans.length - 1]) }
  })
  const ov = html(<Overview />)
  const figures: Places['figures'] = {}
  for (const el of all(ov, hasClass('diag-card'))) {
    figures[text(first(el, hasClass('diag-card-label')))] = { title: text(first(el, hasClass('diag-card-title'))), sub: text(first(el, hasClass('diag-card-sub'))) }
  }
  const line = first(ov, hasClass('overview-diag'))
  const overviewLook = { icon: first(line ?? ov, hasClass('status-icon'))?.attrs.class.match(/status-(ok|warning|failed)/)?.[1] ?? 'none', problem: !!line && hasClass('is-problem')(line) }
  return {
    headline: text(first(page, hasClass('page-sub'))),
    checked: text(first(first(page, hasClass('diag-run'))!, (e) => e.tag === 'span')),
    cards,
    lines,
    header: text(first(first(table ?? page, hasClass('diag-bar')) ?? page, hasClass('small'))),
    rows,
    recent,
    overview: text(first(ov, hasClass('overview-diag'))),
    overviewLook,
    figures,
    count: Number(text(first(html(<Count />), hasClass('admin-count')))),
  }
}

const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`
const ORDER: Record<string, number> = { pass: 0, skipped: 1, warn: 2, fail: 3 }
const ICON: Record<string, string> = { pass: 'ok', skipped: 'warning', warn: 'warning', fail: 'failed' }
const needsAttention = (l: { status: string }) => l.status === 'warn' || l.status === 'fail'
const worst = (ls: Line[]) => ls.reduce<string>((a, l) => (ORDER[l.status] > ORDER[a] ? l.status : a), 'pass')
/** Words that mean the reader's own browser or device. */
const OWN_BROWSER = /\bthis (browser|device)\b|\bhere\b/i
const CONNECTION = / ?(The connection checks from this browser pass\.|Checking the connection from this browser…|\d+ connection checks? from this browser needs? attention: .*)$/

/** Everything two places say differently, in words. */
function disagreements(c: Case, p: Places): string[] {
  const out: string[] = []
  const say = (ok: boolean, what: string) => ok || out.push(what)
  const server = CARDS.flatMap((id) => p.lines[id].filter((l) => SERVER_IDS.includes(l.check)))
  const current = server.length > 0

  // The headline, Overview's line and the Admin count.
  const headline = p.headline.replace(CONNECTION, '')
  const overview = p.overview.replace(/ ?Open Diagnostics$/, '').replace(/ Checked [^.]*(\.|, checking again…)$/, '')
  say(headline === overview, `Overview says "${overview}", Diagnostics "${headline}"`)
  const people = Number(headline.match(/(\d+) (?:person is|people are) not receiving notifications\./)?.[1] ?? 0)
  const failed = server.filter((l) => l.status === 'fail').length
  say(p.count === failed + people, `the Admin count is ${p.count}, the page shows ${failed} failing checks and ${people} people not receiving`)
  const named = headline.match(/^(\d+) server checks? needs? attention: (.*?)\.(?: |$)/)
  const want = server.filter(needsAttention).map((l) => SERVER_CHECKS[l.check as ServerCheck['id']].name)
  if (current) {
    say((named?.[2] ?? '') === want.join(', '), `the headline names "${named?.[2] ?? ''}", the check lines need attention: "${want.join(', ')}"`)
    say(want.length > 0 || headline.startsWith('The server checks pass.'), `nothing needs attention, the headline says "${headline}"`)
    say(p.checked.startsWith('checked '), `a current run, the page says "${p.checked}"`)
  } else {
    say(/^(Checking the server…|The last server checks are from .*: run them again to see how it is now\.|The server checks have not run yet\.)/.test(headline), `no current run, the headline says "${headline}"`)
    say(p.count === people, `no current run, the Admin count is ${p.count}`)
  }

  // Overview's line draws what it names as the cards draw it: the worst of
  // the server checks that need attention (a person not receiving is what
  // the devices check warns for), marked as a problem as those cards are;
  // with no current run, a triangle, unmarked unless someone is not receiving.
  const attention = [...server.filter(needsAttention), ...(people > 0 ? [{ status: 'warn' }] : [])] as Line[]
  const look = current || people > 0 ? { icon: attention.length ? ICON[worst(attention)] : 'ok', problem: attention.length > 0 } : { icon: 'warning', problem: false }
  say(p.overviewLook.icon === look.icon && p.overviewLook.problem === look.problem, `Overview's line is ${JSON.stringify(p.overviewLook)}, its checks ${JSON.stringify(look)}`)
  // A card whose only problems are server checks looks as Overview's line does when it is the only one.
  const troubled = CARDS.filter((id) => p.lines[id].some(needsAttention))
  if (current && troubled.length === 1 && p.lines[troubled[0]].filter(needsAttention).every((l) => SERVER_IDS.includes(l.check))) {
    const card = p.cards[troubled[0]]
    say(card.icon === p.overviewLook.icon && card.problem === p.overviewLook.problem, `the ${troubled[0]} card is ${card.icon}${card.problem ? ', marked' : ''}; Overview's line, naming it, ${p.overviewLook.icon}${p.overviewLook.problem ? ', marked' : ''}`)
  }

  // Each card and the check lines behind it.
  for (const id of CARDS) {
    const card = p.cards[id]
    const ls = p.lines[id]
    const browserWaits = (id === 'https' || id === 'live') && !c.conn && !ls.some(needsAttention)
    const icon = ls.length === 0 || browserWaits ? 'running' : ICON[worst(ls)]
    say(card.icon === icon, `the ${id} card shows ${card.icon}, its checks ${icon} (${ls.map((l) => `${l.check} ${l.status}`).join(', ')})`)
    say(card.whatToDo === ls.some(needsAttention), `the ${id} card ${card.whatToDo ? 'has' : 'has no'} What to do; its checks: ${ls.map((l) => l.status).join(', ')}`)
    if (ls.length === 0 && !browserWaits) say(/^(Checking…|Not checked)$/.test(card.title), `the ${id} card has no checks and says "${card.title}"`)
  }
  const line = (id: string) => server.find((l) => l.check === id)
  for (const id of SERVER_IDS as ServerCheck['id'][]) {
    const l = line(id)
    if (!l) continue
    const want = id === 'database' && l.status === 'warn' ? DATA_FOLDER_OPEN : SERVER_TITLES[id][needsAttention(l) ? 1 : 0]
    say(l.title === want, `the ${id} line's title "${l.title}" is not its ${l.status} title "${want}"`)
  }
  const db = line('database')
  if (db) say(p.cards.database.title === { pass: 'Writable', warn: 'Readable by others', fail: 'Not writable' }[db.status], `Database: "${p.cards.database.title}", its line ${db.status}`)
  const keys = line('push-keys')
  if (keys) say(p.cards.push.title === (keys.status === 'pass' ? 'Keys in place' : 'Keys not usable'), `Push: "${p.cards.push.title}", push keys ${keys.status}`)
  const reach = line('push-reach')
  if (reach) {
    const every = /Every push service answers/.test(reach.found)
    say(every ? p.cards.push.sub === 'Apple, Google and Mozilla reachable' : reach.found.startsWith(p.cards.push.sub), `Push says "${p.cards.push.sub}", push services "${reach.found}"`)
  }
  const proxies = line('trusted-proxies')
  if (proxies && c.conn && !c.conn.results.some(needsAttention)) {
    say((p.cards.live.title === 'Trusts every private network') === (proxies.status === 'warn'), `Live connection: "${p.cards.live.title}", trusted proxies ${proxies.status}`)
  }
  // RC6: the request limit's refusals, when nothing else on the card is wrong.
  const refused = line('requests')
  if (refused && proxies?.status !== 'warn' && !c.conn?.results.some(needsAttention)) {
    say((p.cards.live.title === 'Requests refused') === (refused.status === 'warn'), `Live connection: "${p.cards.live.title}", requests ${refused.status}`)
    if (refused.status === 'warn') {
      const n = Number(refused.found.match(/^Requests refused: (\d+) in the last hour/)?.[1] ?? -1)
      say(p.cards.live.sub.startsWith(`${n} in the last hour, mostly `), `Live connection says "${p.cards.live.sub}", the requests line "${refused.found}"`)
    }
  }
  if (c.conn) say(c.https ? p.cards.https.title !== 'Plain HTTP' : p.cards.https.title === 'Plain HTTP', `HTTPS: "${p.cards.https.title}" on ${c.https ? 'https' : 'http'}`)

  devices(p, line, people, say)
  deliveries(c, p, line, say)
  return out
}

/** The Devices card, its two lines, the device list and the headline's people. */
function devices(p: Places, line: (id: string) => Line | undefined, people: number, say: (ok: boolean, what: string) => void) {
  const card = p.cards.devices
  const dev = line('devices')
  if (!dev || dev.status === 'fail') {
    if (dev) say(card.title === 'Not checked' && !/receiving/.test(card.sub), `a device list that cannot be read: "${card.title}", "${card.sub}"`)
    return
  }
  const rows = p.rows.filter((r) => r.device)
  const by = (s: string) => rows.filter((r) => r.status.startsWith(s)).length
  const [r, w, f] = [by('Receiving'), by('Waiting for its first notification'), by('Not receiving')]
  const update = rows.filter((x) => x.marks.includes('Needs to open Skirl once to update')).length
  const untied = rows.filter((x) => x.marks.includes('Needs Skirl opened once')).length
  const test = rows.filter((x) => Object.values(ATTENTION).some((a) => x.texts.includes(a))).length
  const code = rows.filter((x) => /Last error, (just now|\d+ min ago|\d+ h ago):/.test(x.texts)).length
  const persons = [...new Set(p.rows.map((x) => x.person))]
  const notReceiving = persons.filter((who) => !rows.some((x) => x.person === who && x.status.startsWith('Receiving'))).length
  const toUpdate = update ? `, ${update} ${update === 1 ? 'needs' : 'need'} to open Skirl once to update` : ''
  say(card.sub === `${r} receiving, ${w} waiting, ${f} failing${toUpdate}`, `Devices says "${card.sub}", the list ${r} receiving, ${w} waiting, ${f} failing${toUpdate}`)
  const title =
    notReceiving > 0
      ? plural(notReceiving, 'person not receiving', 'people not receiving')
      : f > 0
        ? plural(f, 'device not receiving', 'devices not receiving')
        : code > 0
          ? plural(code, "device where Skirl's code failed", "devices where Skirl's code failed")
          : test > 0
            ? plural(test, 'device needs a test', 'devices need a test')
            : untied > 0
              ? plural(untied, 'device needs Skirl opened once', 'devices need Skirl opened once')
              : 'Everyone receiving'
  say(card.title === title, `Devices says "${card.title}", the list "${title}"`)
  // A line that is no device names the browser that reported, or says there is none yet: the browsers are counted apart (RC4).
  const browsers = p.rows.filter((x) => !x.device && !/^No (device|browser) yet$/.test(x.label)).length
  const header = `${plural(rows.length, 'device', 'devices')}, ${plural(persons.length, 'person', 'people')}${browsers ? `, ${plural(browsers, 'browser', 'browsers')} without notifications` : ''}`
  say(p.header === header, `the list's header "${p.header}", its rows ${rows.length} devices and ${browsers} browsers of ${persons.length}`)
  say(people === notReceiving, `the headline: ${people} people not receiving, the list ${notReceiving}`)
  const overview = [`${r} receiving`, `${w} waiting`, `${f} not receiving`].filter((x) => !x.startsWith('0 ')).join(', ') || 'none'
  const fig = p.figures.Devices
  say(fig?.title === plural(rows.length, 'device', 'devices') && fig.sub === overview, `Overview's Devices "${fig?.title}", "${fig?.sub}", the list ${rows.length}: ${overview}`)
  say(dev.found.startsWith(`${plural(r, 'device', 'devices')} receiving, ${w} waiting, ${f} failing.`), `the devices line "${dev.found}", the list ${r}/${w}/${f}`)
  say(notReceiving === 0 || dev.found.includes(`${plural(notReceiving, 'person has', 'people have')} no device receiving.`), `the devices line "${dev.found}", ${notReceiving} not receiving`)
  say((dev.status === 'warn') === (notReceiving + f + code + test > 0), `the devices line ${dev.status}, the list: ${notReceiving} people, ${f} failing, ${code} errors, ${test} tests`)
  const signIns = line('device-sign-ins')
  if (signIns) say((signIns.status === 'warn') === untied > 0 && (untied === 0 || signIns.found.startsWith(plural(untied, 'device needs', 'devices need'))), `sign-ins "${signIns.found}", ${untied} marked`)
  say((card.title === 'Everyone receiving') === (dev.status === 'pass' && signIns?.status !== 'warn'), `Devices "${card.title}", its lines ${dev.status} and ${signIns?.status}`)
}

/** The Deliveries card, its lines, Recent deliveries and Overview's figures. */
function deliveries(c: Case, p: Places, line: (id: string) => Line | undefined, say: (ok: boolean, what: string) => void) {
  const card = p.cards.deliveries
  const del = line('deliveries')
  if (!del) return
  if (del.status === 'fail') return say(card.title === 'Not checked', `a delivery log that cannot be read: "${card.title}"`)
  const day = p.recent.filter((x) => x.at >= c.now - 86_400)
  let tried = 0
  let received = 0
  let skipped = 0
  let failed = 0
  let restarted = 0
  for (const x of day) {
    // RC7: a repeats group's line says first how many notifications it
    // took, by what became of them, as the card counts them ("Repeated
    // ×5: 7 notifications to 2 devices, 3 received, 3 waiting, 1 queued."),
    // then what each device got, then what its repeats came to.
    const g = x.sentence.match(/^Repeated ×\d+: (\d+) notifications? to \d+ devices?((?:, \d+ (?:received|waiting|queued|failed|skipped|stopped))*)\. (Reached .*)$/)
    const took: Record<string, number> = {}
    for (const [, k, w] of (g?.[2] ?? '').matchAll(/, (\d+) (\w+)/g)) took[w ?? ''] = Number(k)
    const sentence = g ? (g[3] ?? '').replace(/ (?:\d+ repeats? (?:was|were) added|\d+ quiet updates? carried) .*$/, '') : x.sentence
    // "Reached 1 of 3 devices. ann's Pixel 8 skipped (muted), bob's Firefox waiting."
    const m = sentence.match(/^Reached (\d+) of (\d+) devices?\.(?: (.*)\.)?$/)
    say(!!m, `a delivery line "${x.sentence}"`)
    const parts = (m?.[3] ?? '').split(', ').filter(Boolean).map((q) => q.match(/^.+?'s .+ (waiting|queued|skipped|failed)(?: \((.*)\))?$/))
    say(parts.every(Boolean), `a delivery line "${x.sentence}"`)
    const of = (status: string, reason?: string) => parts.filter((q) => q?.[1] === status && (reason === undefined || q[2] === reason)).length
    restarted += of('failed', 'server restarted')
    if (g) {
      tried += Number(g[1])
      received += took.received ?? 0
      skipped += took.skipped ?? 0
      failed += took.failed ?? 0
      continue
    }
    received += Number(m?.[1] ?? 0)
    const stop = of('failed', 'no access to the topic')
    skipped += of('skipped')
    tried += Number(m?.[2] ?? 0) - of('skipped') - stop
    failed += of('failed') - stop
  }
  const tests = Number(card.sub.match(/, (\d+) of them (?:a test|tests)$/)?.[1] ?? 0)
  const messages = Number(p.figures.Messages?.title.match(/^(\d+) today$/)?.[1] ?? -1)
  const n = (re: RegExp) => Number(card.sub.match(re)?.[1] ?? NaN)
  switch (card.title) {
    case 'Nothing to send':
      say(day.length === 0 && messages === 0, `Nothing to send, beside ${day.length} deliveries of the day and ${messages} messages today`)
      break
    case 'None due':
      say(day.length === 0 && card.sub === `${plural(messages, 'message', 'messages')} in the last 24 hours, no device subscribed`, `None due "${card.sub}", ${day.length} deliveries, ${messages} messages`)
      break
    case 'None sent':
      say(tried === 0 && card.sub === `${skipped} skipped in the last 24 hours, none failed`, `None sent "${card.sub}", the list ${tried} sent, ${skipped} skipped`)
      break
    case 'Getting through':
    case 'Notifications failing': {
      const total = card.title === 'Getting through' ? n(/^(\d+) sent/) : n(/ of (\d+) failed/)
      say(total === tried + tests, `${card.title} counts ${total}, the list ${tried} and ${tests} tests`)
      if (card.title === 'Notifications failing') say(n(/^(\d+) of/) === failed, `${card.title}: ${n(/^(\d+) of/)} failed, the list ${failed}`)
      else {
        const got = n(/, (\d+) received/)
        say(got >= received && got <= received + tests && Number(p.figures.Deliveries?.sub.match(/^(\d+) received/)?.[1]) === got, `received: card ${got}, list ${received} (+${tests} tests), Overview "${p.figures.Deliveries?.sub}"`)
        say(failed === restarted && (restarted === 0 || n(/, (\d+) given up at a restart/) === restarted), `Getting through "${card.sub}", the list ${failed} failed, ${restarted} at a restart`)
      }
      const said = failed === 0 ? `${plural(total, 'notification was', 'notifications were')} sent` : `${failed} of ${total} notifications failed`
      say(del.found.includes(said), `the deliveries line "${del.found}", the card ${total}, ${failed} failed`)
      break
    }
    case "Refused on a member's topic":
      say(line('admin-sends')?.status === 'warn' && !needsAttention(del), `Refused on a member's topic, admin-sends ${line('admin-sends')?.status}, deliveries ${del.status}`)
      break
    default:
      say(false, `the Deliveries card says "${card.title}"`)
  }
  say((card.title === 'Notifications failing') === (del.status === 'warn'), `Deliveries "${card.title}", its line ${del.status}`)
}

describe('Diagnostics, Overview and the Admin count say the same', () => {
  beforeAll(() => {
    vi.useFakeTimers({ toFake: ['Date'] })
  })
  afterAll(() => {
    vi.useRealTimers()
  })

  const seen = { titles: new Set<string>(), states: new Set<string>() }
  for (const [name, c] of cases()) {
    it(`in "${name}"`, () => {
      const p = render(c)
      expect(disagreements(c, p)).toEqual([])
      // RC1, item 7: a row is every person's device, read by any admin, so
      // what it says is about the device it names, never the reader's own.
      for (const r of p.rows) expect(`${r.person}: ${r.texts}`).not.toMatch(OWN_BROWSER)
      // A card's second line starts as a sentence does (the polish list
      // before 1.0.0: "nothing published…", "the device list…"), the HTTPS
      // card's host name aside.
      for (const id of CARDS) if (id !== 'https' && p.cards[id].sub) expect(p.cards[id].sub, `the ${id} card`).toMatch(/^[\p{Lu}\d]/u)
      for (const id of CARDS) seen.titles.add(`${id}: ${p.cards[id].title.replace(/^\d+ /, 'N ')}`)
      for (const l of Object.values(p.lines).flat()) seen.states.add(`${l.check} ${l.status}`)
    })
  }

  // The scenes and their variants put every check in every state it has.
  it('in every state of every check and card', () => {
    const states: Record<string, CheckStatus[]> = {
      database: ['pass', 'warn', 'fail'],
      'trusted-proxies': ['pass', 'warn'],
      'push-keys': ['pass', 'fail'],
      'push-reach': ['pass', 'warn', 'fail', 'skipped'],
      devices: ['pass', 'warn', 'fail'],
      'device-sign-ins': ['pass', 'warn'],
      deliveries: ['pass', 'warn', 'fail'],
      'admin-sends': ['pass', 'warn'],
      requests: ['pass', 'warn'],
      https: ['pass', 'fail'],
      websocket: ['pass', 'fail'],
      clock: ['pass', 'fail'],
    }
    const missing = Object.entries(states).flatMap(([id, ss]) => ss.filter((s) => !seen.states.has(`${id} ${s}`)).map((s) => `${id} ${s}`))
    expect(missing).toEqual([])
    const titles = [
      'database: Writable', 'database: Readable by others', 'database: Not writable', 'database: Checking…', 'database: Not checked',
      'https: Valid certificate', 'https: Not passed on', 'https: Plain HTTP', 'https: Checking…',
      'live: Passing through proxy', 'live: Held back by the proxy', 'live: Trusts every private network', 'live: Requests refused', 'live: Checking…',
      'push: Keys in place', 'push: Keys not usable', 'push: Checking…',
      'devices: Everyone receiving', 'devices: N person not receiving', 'devices: N people not receiving', 'devices: N device not receiving',
      "devices: N device where Skirl's code failed", 'devices: N devices need a test', 'devices: N device needs Skirl opened once', 'devices: Not checked', 'devices: Checking…',
      'deliveries: Nothing to send', 'deliveries: None due', 'deliveries: None sent', 'deliveries: Getting through', 'deliveries: Notifications failing',
      "deliveries: Refused on a member's topic", 'deliveries: Not checked', 'deliveries: Checking…',
    ]
    expect(titles.filter((t) => !seen.titles.has(t))).toEqual([])
  })
})
