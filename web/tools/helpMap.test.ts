// SPDX-License-Identifier: AGPL-3.0-only

// The help map (docs/help/map.json; docs/specs/T2.md, section 1): every
// thing a person can do or be shown, to the help page and heading that
// explains it. This test checks that every entry names a page and heading
// that exist, and finds what the web app defines — its pages (routes), the
// senders, the sections of both Settings, the setup wizard's checks, the
// errors the app words itself — failing when one has no entry, or an entry
// names one that no longer exists. cmd/skirl/helpmap_test.go does the same
// for what the server defines. "screen" (the tabs, button groups, menus and
// forms) is the map's own list: each entry must still resolve.

import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { describe, expect, it } from 'vitest'
import { SETTINGS_SECTIONS } from '../src/admin/settingsSections.ts'
import { anchorsOf } from '../src/lib/slug.ts'
import { SENDERS } from '../src/topic/senders.ts'

const ROOT = new URL('../..', import.meta.url).pathname
const HELP = join(ROOT, 'docs/help')
const SRC = join(ROOT, 'web/src')

type HelpMap = Record<string, Record<string, string>>

function readHelpMap(): HelpMap {
  const raw = JSON.parse(readFileSync(join(HELP, 'map.json'), 'utf8')) as Record<string, unknown>
  return Object.fromEntries(Object.entries(raw).filter(([k]) => !k.startsWith('_'))) as HelpMap
}

const pages = readdirSync(HELP)
  .filter((f) => f.endsWith('.md'))
  .map((f) => f.slice(0, -3))
const anchors = new Map(pages.map((p) => [p, anchorsOf(readFileSync(join(HELP, `${p}.md`), 'utf8'))]))

/** Whether "page" or "page#heading" names a help page and heading that exist. */
function resolves(target: string): boolean {
  const [page, heading, extra] = target.split('#')
  if (extra !== undefined || !anchors.has(page)) return false
  return heading === undefined || (anchors.get(page)?.has(heading) ?? false)
}

const src = (path: string) => readFileSync(join(SRC, path), 'utf8')

/** The web app's own items, by kind, as the map keys them. */
function webItems(): Record<string, string[]> {
  const router = src('router.tsx')
  const top = [...router.matchAll(/path: '(\/[^']*)'/g)].map((m) => m[1]).filter((p) => p !== '*')
  const admin = [...router.matchAll(/path: '([a-z][a-z/:-]*)', lazy: admin\(/g)].map((m) => `/admin/${m[1]}`)
  const settings = src('routes/Settings.tsx')
  const userSections = [...(settings.split('const SECTIONS = [')[1]?.split('] as const')[0] ?? '').matchAll(/\{ id: '([a-z-]+)'/g)].map((m) => m[1])
  const setupChecks = [...new Set([...src('setup/checks.ts').matchAll(/\bid: '([a-z-]+)', status:/g)].map((m) => m[1]))]
  const appErrors = [...src('lib/errors.ts').matchAll(/case (\d{5}):/g)].map((m) => m[1])
  return {
    route: [...new Set([...top, '/admin', ...admin])],
    sender: SENDERS.map((s) => s.id),
    settingsPage: [...SETTINGS_SECTIONS.map((s) => `admin/${s.id}`), ...userSections.map((s) => `user/${s}`)],
    check: setupChecks.map((c) => `setup/${c}`),
    error: [...appErrors, 'network'],
  }
}

/** Kinds and keys this test owns: the rest are the server's (cmd/skirl/helpmap_test.go). */
const owned = (kind: string, key: string) =>
  ['route', 'sender', 'settingsPage', 'screen'].includes(kind) || (kind === 'check' && key.startsWith('setup/')) || (kind === 'error' && key === 'network')

describe('the help map', () => {
  const map = readHelpMap()
  const items = webItems()

  it('finds what the web app defines', () => {
    expect(items.route).toEqual(expect.arrayContaining(['/inbox', '/topics/:name', '/connect', '/help/:page', '/admin/settings/:section', '/admin']))
    expect(items.sender.length).toBeGreaterThanOrEqual(16)
    expect(items.settingsPage.length).toBeGreaterThanOrEqual(10)
    expect(items.check.length).toBeGreaterThanOrEqual(6)
    expect(items.error.length).toBeGreaterThanOrEqual(30)
  })

  it('has an entry for each of them', () => {
    const missing: string[] = []
    for (const [kind, keys] of Object.entries(items)) for (const k of keys) if (!map[kind]?.[k]) missing.push(`${kind} ${k}`)
    expect(missing, 'add these to docs/help/map.json, each with the page#heading that explains it').toEqual([])
  })

  it('has no entry for what is gone', () => {
    const stale: string[] = []
    for (const [kind, entries] of Object.entries(map)) {
      if (kind === 'screen') continue
      for (const k of Object.keys(entries)) if (owned(kind, k) && !items[kind]?.includes(k)) stale.push(`${kind} ${k}`)
    }
    expect(stale).toEqual([])
  })

  it('names, for every entry, a help page and heading that exist', () => {
    const wrong: string[] = []
    for (const [kind, entries] of Object.entries(map)) for (const [k, target] of Object.entries(entries)) if (!resolves(target)) wrong.push(`${kind} ${k} → ${target}`)
    expect(wrong).toEqual([])
  })

  it('lists the screens: every tab, button group, menu and form', () => {
    expect(Object.keys(map.screen ?? {}).length).toBeGreaterThanOrEqual(80)
    for (const k of Object.keys(map.screen ?? {})) expect(k, 'a screen is "<Screen> › <label as shown>"').toMatch(/^[^›]+ › .+$/)
  })

  it('reads entries as pages and headings', () => {
    expect(resolves('start-here')).toBe(true)
    expect(resolves('no-such-page')).toBe(false)
    expect(resolves('start-here#no-such-heading')).toBe(false)
  })
})
