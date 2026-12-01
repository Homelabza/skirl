// SPDX-License-Identifier: AGPL-3.0-only

import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { renderToStaticMarkup } from 'react-dom/server'
import { MemoryRouter } from 'react-router'
import { beforeAll, describe, expect, it } from 'vitest'
import { Overview } from '../admin/Overview.tsx'
import { manageKeys } from '../api/manage.ts'
import { keys } from '../api/queries.ts'
import { adminKeys } from '../api/setup.ts'
import type { AdminDevices, DiagnosticsState, ServerCheck } from '../api/types.ts'
import { Diagnostics } from '../routes/Diagnostics.tsx'
import { cardsOf } from './diagnosticsCards.ts'
import { ServerCheckLine } from './StepPush.tsx'

// docs/specs/T3.md, item 4: Overview and Diagnostics cannot disagree. Both
// pages are rendered from the same cached answers, and what Overview says
// about the server checks must be what Diagnostics' headline says. (Before
// T3, a warning from the devices or deliveries check made Overview say
// "1 server check needs attention." while Diagnostics said "The server is
// healthy.": those two checks had no card there.)

beforeAll(() => {
  const location = { protocol: 'https:', hostname: 'notify.example.com', origin: 'https://notify.example.com' }
  Object.assign(globalThis, { window: { location } })
})

const pass = (id: ServerCheck['id']): ServerCheck => ({ id, status: 'pass', found: 'Fine.' })

function render(state: DiagnosticsState, notReceiving = 0) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } })
  qc.setQueryData(adminKeys.diagnostics, state)
  qc.setQueryData<Partial<AdminDevices>>(adminKeys.devices, { rows: [], devices: 0, people: 1, not_receiving: notReceiving, by_state: {} })
  qc.setQueryData(manageKeys.overview, {
    version: '1', commit: '', built_at: '', started_at: 0, uptime_seconds: 60, database_bytes: 1, users: 1, topics: 0,
    devices: {}, messages_24h: 0, messages_7d: 0, deliveries_24h: {}, deliveries_7d: {}, busiest: [],
  })
  qc.setQueryData(keys.setup, {
    needs_admin: false, token_required: false, completed: true, step: 3,
    settings: {
      base_url: { value: 'https://notify.example.com', locked: false },
      proxy_enabled: { value: true, locked: false },
      proxy_trusted: { value: ['172.18.0.0/16'], locked: false },
      skipped: [], completed_at: 1,
    },
  })
  const html = (page: React.ReactNode) =>
    renderToStaticMarkup(
      <QueryClientProvider client={qc}>
        <MemoryRouter>{page}</MemoryRouter>
      </QueryClientProvider>,
    )
  const text = (s: string) => s.replace(/<[^>]+>/g, '').replace(/&#x27;/g, "'").replace(/\s+/g, ' ').trim()
  const overview = html(<Overview />).match(/<p class="overview-diag[^"]*">(.*?)<\/p>/s)?.[1] ?? ''
  const diagnostics = html(<Diagnostics />).match(/<p class="page-sub">(.*?)<\/p>/s)?.[1] ?? ''
  // Overview's line ends with when it was checked and its link.
  return { overview: text(overview).replace(/ Checked .*$/, '').replace(/Open Diagnostics$/, '').trim(), diagnostics: text(diagnostics) }
}

const now = () => Math.floor(Date.now() / 1000) - 60

describe('Overview and Diagnostics', () => {
  const all = (['database', 'push-keys', 'push-reach', 'devices', 'deliveries'] as const).map(pass)
  const cases: [string, ServerCheck[], number][] = [
    ['every check passes', all, 0],
    ['the devices check warns (a device whose registration is gone)', all.map((c) => (c.id === 'devices' ? { ...c, status: 'warn' as const } : c)), 0],
    ['the devices check warns (someone with no device receiving)', all.map((c) => (c.id === 'devices' ? { ...c, status: 'warn' as const } : c)), 1],
    ['the deliveries check warns', all.map((c) => (c.id === 'deliveries' ? { ...c, status: 'warn' as const } : c)), 0],
    ['the database fails and push services warn', all.map((c) => (c.id === 'database' ? { ...c, status: 'fail' as const } : c.id === 'push-reach' ? { ...c, status: 'warn' as const } : c)), 0],
  ]
  for (const [name, checks, notReceiving] of cases) {
    it(`say the same when ${name}`, () => {
      const { overview, diagnostics } = render({ last: { at: now(), checks }, running: false }, notReceiving)
      expect(overview).not.toBe("")
      expect(diagnostics.startsWith(overview), `Overview: "${overview}"\nDiagnostics: "${diagnostics}"`).toBe(true)
    })
  }

  it('say the same while a run older than half an hour is checked again', () => {
    const { overview, diagnostics } = render({ last: { at: now() - 3600, checks: all.map((c) => ({ ...c, status: 'fail' as const })) }, running: true })
    expect(diagnostics.startsWith(overview), `Overview: "${overview}"\nDiagnostics: "${diagnostics}"`).toBe(true)
  })

  // docs/specs/T4.md, item 5: a quiet server is not a problem, and both pages say so.
  it('say the server checks pass on a quiet server, and the Deliveries card says nothing was published', () => {
    const quiet = all.map((c) => (c.id === 'deliveries' ? { ...c, counts: { queued: 0, sent: 0, received: 0, skipped: 0, failed: 0, messages: 0 } } : c))
    const { overview } = render({ last: { at: now(), checks: quiet }, running: false })
    expect(overview).toBe('The server checks pass.')
    const cards = cardsOf(null, quiet, false, { https: true, hostname: 'notify.example.com' })
    expect(cards.find((c) => c.id === 'deliveries')).toMatchObject({ status: 'pass', title: 'Nothing to send', sub: 'Nothing published in the last 24 hours' })
  })
})

// docs/specs/T4.md, item 5: a failing deliveries check says which devices,
// and What to do links to the delivery log with those failures.
describe('the deliveries check’s What to do', () => {
  it('links to the failed deliveries', () => {
    const c: ServerCheck = {
      id: 'deliveries',
      status: 'warn',
      found: 'In the last 24 hours 1 of 10 notifications failed: 1 to Pixel 8 (ann).',
      means: 'Those devices missed these notifications.',
      fix: 'The delivery log, with Status set to Failed, shows what the push service answered for each.',
      link: { label: 'Open the failed deliveries', to: '/admin/log?status=failed&device=3' },
    }
    const html = (check: ServerCheck) =>
      renderToStaticMarkup(
        <MemoryRouter>
          <ServerCheckLine c={check} />
        </MemoryRouter>,
      )
    expect(html(c)).toContain('1 to Pixel 8 (ann).')
    expect(html(c)).toContain('<a href="/admin/log?status=failed&amp;device=3"')
    expect(html(c)).toContain('Open the failed deliveries</a>')
    // A check that passes shows no link.
    expect(html({ ...c, status: 'pass' })).not.toContain('Open the failed deliveries')
  })
})
