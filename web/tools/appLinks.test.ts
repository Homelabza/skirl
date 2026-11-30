// SPDX-License-Identifier: AGPL-3.0-only

import { readdirSync, readFileSync } from 'node:fs'
import { dirname, join, resolve } from 'node:path'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createElement as h, type ReactNode } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { matchRoutes, MemoryRouter } from 'react-router'
import { beforeAll, describe, expect, it } from 'vitest'
import { LogLine } from '../src/admin/DeliveryLog.tsx'
import { SETTINGS_SECTIONS } from '../src/admin/settingsSections.ts'
import { ApiError } from '../src/api/client.ts'
import F from '../src/api/fixtures/contract4.json'
import CHECK_LINKS from '../src/api/fixtures/checkLinks.json'
import { pushKeys } from '../src/api/push.ts'
import type { AdminDeviceRow, Delivery, LogRow, ServerCheck, Topic } from '../src/api/types.ts'
import { DeviceRow } from '../src/components/AdminDevicesTable.tsx'
import { CheckLine } from '../src/components/CheckLine.tsx'
import { DeliveryLines } from '../src/components/DeliveryLines.tsx'
import { ErrorText } from '../src/components/ErrorText.tsx'
import { HelpEntry } from '../src/components/HelpEntry.tsx'
import { checkHelp, deviceHelp } from '../src/help/entries.ts'
import { HelpFooter } from '../src/help/HelpFooter.tsx'
import { helpLinkTarget } from '../src/help/links.ts'
import { HELP_PAGE_IDS, isHelpPage } from '../src/help/pages.ts'
import { anchorsOf } from '../src/lib/slug.ts'
import { routes } from '../src/router.tsx'
import { cardsOf } from '../src/setup/diagnosticsCards.ts'
import { ServerCheckLine } from '../src/setup/StepPush.tsx'
import { keys } from '../src/api/queries.ts'
import { SetupHere } from '../src/help/SetupHere.tsx'
import { SENDERS } from '../src/topic/senders.ts'
import { WEBHOOKS } from '../src/topic/webhookSnippets.ts'
import { notificationLinks, type Opened } from './notificationLinks.ts'

// Every link a server check, a delivery status, an error message, a help
// page or Help's footer can produce resolves to a page of
// web/src/router.tsx, and carries only query parameters that page reads
// (its handle.query, checked against the page's code below), or is a file
// the server serves itself (the licences), with no query. A check once
// linked to /admin/deliveries, an API path, and the app answered "Nothing
// here".

const ROOT = new URL('../..', import.meta.url).pathname
const SRC = join(ROOT, 'web/src')
const HELP = join(ROOT, 'docs/help')
const ORIGIN = 'https://notify.example.com'
const read = (p: string) => readFileSync(p, 'utf8')
const goSources = (dir: string) =>
  readdirSync(join(ROOT, dir))
    .filter((f) => f.endsWith('.go') && !f.endsWith('_test.go'))
    .map((f) => read(join(ROOT, dir, f)))
    .join('\n')
const all = (src: string, re: RegExp) => [...new Set([...src.matchAll(re)].map((m) => m[1]))].sort()

type Produced = { from: string; link: string }

/** Every href in rendered markup. */
function hrefs(node: ReactNode, seed?: (qc: QueryClient) => void): string[] {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } })
  seed?.(qc)
  const html = renderToStaticMarkup(h(QueryClientProvider, { client: qc }, h(MemoryRouter, null, node)))
  return [...html.matchAll(/href="([^"]*)"/g)].map((m) => m[1].replace(/&amp;/g, '&'))
}

// ---- What produces links ----

/** Server checks: each check's line on Diagnostics and in the wizard, with every link the server gives it (checkLinks.json), and the cards' Learn more. */
function fromChecks(): Produced[] {
  const out: Produced[] = []
  const ids = all(goSources('internal/diagnostics'), /Check\{ID:\s*"([a-z-]+)"/g)
  for (const id of ids) {
    const links = CHECK_LINKS.links.filter((l) => l.check === id)
    for (const link of [undefined, ...links]) {
      const c = { id, status: 'warn', found: 'Found.', fix: 'Fix.', link: link && { label: link.label, to: link.to } } as ServerCheck
      for (const l of hrefs(h(ServerCheckLine, { c }))) out.push({ from: `server check ${id}${link ? ` (${link.case})` : ''}`, link: l })
    }
  }
  const browser = (read(join(SRC, 'setup/checks.ts')).match(/export type CheckId = ([^\n]+)/)?.[1] ?? '').match(/'[a-z-]+'/g)?.map((s) => s.slice(1, -1)) ?? []
  for (const id of browser) {
    for (const l of hrefs(h(CheckLine, { check: id, status: 'warn', title: id, found: 'Found.', means: 'Means.' }))) out.push({ from: `browser check ${id}`, link: l })
  }
  for (const card of cardsOf(null, [], false, { https: true, hostname: 'notify.example.com' })) {
    const to = checkHelp(card.server[0]?.id ?? card.browser[0]?.id ?? card.id)
    for (const l of hrefs(h(HelpEntry, { to }))) out.push({ from: `Diagnostics card ${card.id}`, link: l })
  }
  expect(ids.length + browser.length, 'checks found').toBeGreaterThanOrEqual(12)
  return out
}

/** Delivery statuses: every status with every reason the server writes, on a message's deliveries and in the delivery log; every device state. */
function fromStatuses(): Produced[] {
  const out: Produced[] = []
  const statuses = all(read(join(ROOT, 'internal/store/devices.go')), /Delivery[A-Z]\w*\s*=\s*"([a-z]+)"/g)
  const reasons = all(goSources('internal/push'), /Reason\w*\s*=\s*"([^"]+)"/g)
  expect(statuses).toEqual(['failed', 'queued', 'received', 'sent', 'skipped'])
  for (const status of statuses) {
    for (const reason of ['', ...reasons, 'push service refused: 410']) {
      for (const handler of [undefined, F.deliveryHandlerFailed.handler]) {
        const d = { ...F.deliveryReceived, status, reason, handler } as Delivery
        const where = `delivery ${status}${reason ? ` (${reason})` : ''}${handler ? ' with a handler failure' : ''}`
        for (const l of hrefs(h(DeliveryLines, { messageId: 'aB3dE5fG7hJ9', now: new Date() }), (qc) => qc.setQueryData(pushKeys.deliveries('aB3dE5fG7hJ9'), [d])))
          out.push({ from: where, link: l })
        for (const test of [false, true]) {
          const r = { ...F.logRow, status, reason, handler, test } as LogRow
          const row = h('table', null, h('tbody', null, h(LogLine, { r, now: new Date(), onDevice: () => undefined })))
          for (const l of hrefs(row)) out.push({ from: `delivery log: ${where}${test ? ', a test' : ''}`, link: l })
        }
      }
    }
  }
  const rowStates = (read(join(SRC, 'api/types.ts')).match(/export type DeviceRowState = ([^\n]+)/)?.[1] ?? '').match(/'[a-z_]+'/g)?.map((s) => s.slice(1, -1)) ?? []
  for (const state of rowStates) {
    for (const base of F.adminDevices.rows) {
      const r = { ...base, state } as AdminDeviceRow
      const row = h('table', null, h('tbody', null, h(DeviceRow, { r, now: new Date(), installLink: `${ORIGIN}/install` })))
      for (const l of hrefs(row)) out.push({ from: `Diagnostics → Devices: ${state}`, link: l })
    }
  }
  for (const state of ['receiving', 'waiting', 'failing']) {
    for (const l of hrefs(h(HelpEntry, { to: deviceHelp(state) }))) out.push({ from: `Settings → Devices: ${state}`, link: l })
  }
  return out
}

/** Error messages: every code the server answers with, the app's own, and a server that cannot be reached. */
function fromErrors(): Produced[] {
  const out: Produced[] = []
  const map = JSON.parse(read(join(HELP, 'map.json'))) as { error: Record<string, string> }
  const codes = [...new Set([...all(goSources('internal/api'), /Code:\s*(\d{5})/g), ...Object.keys(map.error).filter((k) => /^\d+$/.test(k))])].sort()
  expect(codes.length, 'error codes found').toBeGreaterThanOrEqual(80)
  for (const code of codes) {
    const err = new ApiError(Number(code.slice(0, 3)), Number(code), 'example', 30)
    for (const l of hrefs(h(ErrorText, { error: err }))) out.push({ from: `error ${code}`, link: l })
  }
  for (const l of hrefs(h(ErrorText, { error: new TypeError('Failed to fetch') }))) out.push({ from: 'error: no answer from the server', link: l })
  return out
}

/** Help pages: every link in docs/help, as the app renders it. */
function fromHelp(): Produced[] {
  const out: Produced[] = []
  for (const page of HELP_PAGE_IDS) {
    const md = read(join(HELP, `${page}.md`)).replace(/```[\s\S]*?```/g, '').replace(/`[^`\n]*`/g, '')
    const found = [...md.matchAll(/\]\(([^)\s]+)\)/g), ...md.matchAll(/^\s*\[[^\]]+\]:\s*(\S+)/gm)].map((m) => m[1])
    for (const href of found) {
      const to = helpLinkTarget(href)
      if (to === null) out.push({ from: `docs/help/${page}.md`, link: `${href} (shown as plain text)` })
      else if ('app' in to) out.push({ from: `docs/help/${page}.md`, link: to.app.startsWith('#') ? `/help/${page}${to.app}` : to.app })
      else if ('file' in to) out.push({ from: `docs/help/${page}.md`, link: to.file })
    }
  }
  expect(out.filter((p) => SERVED.includes(p.link)).length, 'help pages’ links to the licences').toBeGreaterThanOrEqual(2)
  return out
}

/** Help's footer (RC1, 1.2), with an admin's version and without. */
function fromHelpFooter(): Produced[] {
  const links = [...hrefs(h(HelpFooter, {})), ...hrefs(h(HelpFooter, { version: '1.0.0-rc.1' }))]
  expect([...new Set(links)].sort()).toEqual([...SERVED].sort())
  return links.map((link) => ({ from: 'Help’s footer', link }))
}

/** Help's "Set this up" and "Open your setup" (SEC3, A3): every sender, with a topic each sends to. */
function fromHelpSetup(): Produced[] {
  const out: Produced[] = []
  const topics = SENDERS.map((s, i) => ({
    name: `topic-${i}`, display_name: '', visibility: 'private', retention_days: 30, created_at: 0, can_read: true, can_publish: true,
    subscribed: true, unread: 0, unread_urgent: 0, last_message_time: 0, muted_until: 0, min_priority: 1, can_manage: true,
    senders: [{ template: WEBHOOKS.find((w) => w.id === s.id)?.template ?? s.id, first_at: 0, last_at: i }],
  })) as Topic[]
  for (const s of SENDERS) {
    for (const l of hrefs(h(SetupHere, { id: s.id }), (qc) => qc.setQueryData(keys.topics, topics))) out.push({ from: `Help › ${s.label}: where to set it up`, link: l })
  }
  expect(out.filter((p) => p.link.startsWith('/topics/')).length, 'Open your setup links').toBeGreaterThanOrEqual(WEBHOOKS.length)
  return out
}

// ---- Where a link must land ----

type Handle = { query?: string[] }
/** The files the server serves itself at a fixed address, outside the app's pages: the licences (internal/webui/licences.go). */
const SERVED = all(read(join(ROOT, 'internal/webui/licences.go')), /^\t"(licences\/[^"]+)":/gm).map((p) => `/${p}`)
const userSections = [...(read(join(SRC, 'routes/Settings.tsx')).split('const SECTIONS = [')[1]?.split('] as const')[0] ?? '').matchAll(/\{ id: '([a-z-]+)'/g)].map((m) => m[1])

/** Why a link does not land on a page, or null when it does. */
export function problem(link: string): string | null {
  if (link.endsWith('(shown as plain text)')) return 'Help shows it as plain text: write x.md, ../x.md, #heading or an https address'
  const u = new URL(link, ORIGIN)
  if (u.origin !== ORIGIN) return null // another site: the weekly check's (.github/workflows/security.yml)
  if (SERVED.includes(u.pathname)) return u.search || u.hash ? `${u.pathname} is a file: it reads no query and has no headings` : null
  const matches = matchRoutes(routes, u.pathname)
  const leaf = matches?.at(-1)
  if (!matches || !leaf || leaf.route.path === '*') return `no page at ${u.pathname}`
  const pattern = matches.map((m) => m.route.path ?? '').filter(Boolean).join('/').replace(/\/+/g, '/')
  if (pattern === '/help/:page') {
    const page = leaf.params.page ?? ''
    if (!isHelpPage(page)) return `no help page ${page}`
    const anchor = decodeURIComponent(u.hash.slice(1))
    if (anchor && !anchorsOf(read(join(HELP, `${page}.md`))).has(anchor)) return `no heading #${anchor} on help page ${page}`
  } else if (u.hash) return `${u.hash}: only help pages have headings to link to`
  if (pattern === '/settings/:section' && !userSections.includes(leaf.params.section ?? '')) return `no settings page ${leaf.params.section}`
  if (pattern === '/admin/settings/:section' && !SETTINGS_SECTIONS.some((s) => s.id === leaf.params.section)) return `no admin settings page ${leaf.params.section}`
  const reads = new Set(matches.flatMap((m) => (m.route.handle as Handle | undefined)?.query ?? []))
  const unread = [...new Set(u.searchParams.keys())].filter((k) => !reads.has(k))
  if (unread.length > 0) return `${pattern} does not read ${unread.map((k) => `?${k}=`).join(', ')} (router.tsx, its handle.query)`
  return null
}

// ---- The pages' own code ----

/** The source file of each route's page, read from router.tsx as it imports them. */
function pageFiles(): Map<string, string> {
  const router = read(join(SRC, 'router.tsx'))
  const adminIndex = read(join(SRC, 'admin/index.ts'))
  const imported = (name: string) => router.match(new RegExp(`import \\{[^}]*\\b${name}\\b[^}]*\\} from '(\\./[^']+)'`))?.[1]
  const lazyFile = (name: string) => router.match(new RegExp(`const ${name} = async \\(\\) => \\(\\{ Component: \\(await import\\('(\\./[^']+)'\\)\\)`))?.[1]
  const adminFile = (name: string) => adminIndex.match(new RegExp(`export \\{[^}]*\\b${name}\\b[^}]*\\} from '(\\.{1,2}/[^']+)'`))?.[1]
  const out = new Map<string, string>()
  for (const m of router.matchAll(/\{ path: '([^']+)', (?:element: <(\w+)|lazy: (?:admin\('(\w+)'\)|(\w+)))/g)) {
    const [, path, element, admin, lazy] = m
    const rel = element ? imported(element) : admin ? adminFile(admin) : lazyFile(lazy)
    const file = rel && resolve(admin ? join(SRC, 'admin') : SRC, rel)
    if (file) out.set(path.startsWith('/') || path === '*' ? path : `/admin/${path}`, file)
  }
  return out
}

/** A page's code: its file and the files it imports from this app. */
function codeOf(file: string): string {
  const text = read(file)
  const local = [...text.matchAll(/from '(\.{1,2}\/[^']+\.tsx?)'/g)].map((m) => read(resolve(dirname(file), m[1])))
  return [text, ...local].join('\n')
}

/** Every route with its full pattern and handle. */
function declared(): { pattern: string; query: string[] }[] {
  const out: { pattern: string; query: string[] }[] = []
  const walk = (rs: typeof routes, base: string) => {
    for (const r of rs) {
      const pattern = r.path ? (r.path.startsWith('/') ? r.path : `${base}/${r.path}`) : base
      const query = (r.handle as Handle | undefined)?.query
      if (query) out.push({ pattern, query })
      if (r.children) walk(r.children, pattern)
    }
  }
  walk(routes, '')
  return out
}

describe('every link the app is given resolves to a page that reads its query', () => {
  const sources = {
    'server checks': fromChecks,
    'delivery statuses': fromStatuses,
    'error messages': fromErrors,
    'help pages': fromHelp,
    'help pages’ setup buttons': fromHelpSetup,
    'Help’s footer': fromHelpFooter,
  }

  for (const [name, produce] of Object.entries(sources)) {
    it(`from ${name}`, () => {
      const produced = produce()
      expect(produced.length, `links found from ${name}`).toBeGreaterThan(0)
      const bad = produced.map((p) => ({ ...p, why: problem(p.link) })).filter((p) => p.why !== null)
      expect(bad.map((b) => `${b.from}: ${b.link}: ${b.why}`)).toEqual([])
    })
  }

  it('finds the server checks’ own links', () => {
    expect(CHECK_LINKS.links.map((l) => l.to)).toContain('/admin/log?status=failed')
  })

  it('tells a bad link from a good one', () => {
    expect(problem('/admin/log?status=failed&device=2')).toBeNull()
    expect(problem('/admin/deliveries?status=failed')).toBe('no page at /admin/deliveries')
    expect(problem('/admin/log?state=failed')).toBe('/admin/log does not read ?state= (router.tsx, its handle.query)')
    expect(problem('/help/delivery#no-such-heading')).toBe('no heading #no-such-heading on help page delivery')
    expect(problem('/help/nowhere')).toBe('no help page nowhere')
    expect(problem('/settings/nowhere')).toBe('no settings page nowhere')
    expect(problem('/topics/ops#x')).toBe('#x: only help pages have headings to link to')
    expect(problem('https://ntfy.sh/docs/publish/#message-templating')).toBeNull()
    expect(SERVED).toEqual(['/licences/LICENSE', '/licences/THIRD_PARTY_NOTICES.md'])
    expect(problem('/licences/LICENSE')).toBeNull()
    expect(problem('/licences/COPYING')).toBe('no page at /licences/COPYING')
    expect(problem('/licences/LICENSE#section-13')).toBe('/licences/LICENSE is a file: it reads no query and has no headings')
  })
})

// SEC3, E1: the address a notification opens when tapped. Every push the
// server sends goes through the service worker's own code, and every
// notification and button it shows is tapped (tools/notificationLinks.ts).
describe('every address a tapped notification opens resolves to a page that reads its query', () => {
  let opened: Opened[] = []
  beforeAll(async () => {
    opened = await notificationLinks()
  })

  it('from every push the server sends', () => {
    expect(opened.length, 'addresses opened').toBeGreaterThanOrEqual(20)
    const bad = opened.map((p) => ({ ...p, why: problem(p.link) })).filter((p) => p.why !== null)
    expect(bad.map((b) => `${b.from}: ${b.link}: ${b.why}`)).toEqual([])
    // A view action opens the sender's own address; nothing else leaves this server.
    const away = opened.filter((p) => new URL(p.link, ORIGIN).origin !== ORIGIN)
    expect([...new Set(away.map((p) => p.link))]).toEqual(['https://nas.example.com/'])
  })

  it("taps every page the worker's code can open", () => {
    // Each path the worker names: a literal "/x…", or one after its origin.
    // The API, the icons, pictures and the app's files are fetched or shown, never opened.
    const code = readdirSync(join(SRC, 'sw'))
      .filter((f) => f.endsWith('.ts') && !f.endsWith('.test.ts') && f !== 'fakes.ts')
      .map((f) => read(join(SRC, 'sw', f)))
      .concat(read(join(SRC, 'sw.ts')))
      .join('\n')
    const named = all(code, /(?:['"`]|\$\{(?:env\.)?origin\})\/([a-z][\w-]*)/g).filter((s) => !['api', 'assets', 'file', 'icons'].includes(s))
    expect(named.length, 'pages named in the worker').toBeGreaterThanOrEqual(2)
    const reached = new Set(
      opened
        .map((p) => new URL(p.link, ORIGIN))
        .filter((u) => u.origin === ORIGIN)
        .map((u) => u.pathname.split('/')[1]),
    )
    expect(
      named.filter((s) => !reached.has(s)),
      'pages the worker can open that no tap reached',
    ).toEqual([])
    expect([...reached].sort()).toEqual(['inbox', 'm', 'settings'])
  })
})

describe("each page's handle.query in router.tsx", () => {
  const files = pageFiles()

  it('names the file of each page that has one', () => {
    for (const { pattern } of declared()) expect(files.get(pattern), pattern).toBeTruthy()
    expect(declared().length).toBeGreaterThanOrEqual(10)
  })

  it('lists only parameters the page reads', () => {
    const unread: string[] = []
    for (const { pattern, query } of declared()) {
      const code = codeOf(files.get(pattern) ?? '')
      for (const key of query) if (!new RegExp(`\\.get\\(\\s*'${key}'\\s*\\)`).test(code)) unread.push(`${pattern} ?${key}=`)
    }
    expect(unread, "declared in router.tsx, but no params.get('…') for it in the page's code").toEqual([])
  })
})
