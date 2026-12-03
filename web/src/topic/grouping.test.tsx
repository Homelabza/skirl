// SPDX-License-Identifier: AGPL-3.0-only

import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { createMemoryRouter, RouterProvider } from 'react-router'
import { describe, expect, it } from 'vitest'
import { Overview as OverviewPage } from '../admin/Overview.tsx'
import { DefaultsForm } from '../admin/SettingsForms.tsx'
import { SETTINGS_SECTIONS } from '../admin/settingsSections.ts'
import { manageKeys } from '../api/manage.ts'
import type { ConsoleSettings, Overview, Topic } from '../api/types.ts'
import { all, first, parse, text } from '../test/html.ts'
import { SettingsTab } from './SettingsTab.tsx'
import { groupingDayText, groupingOf, quietOk } from './topicLib.ts'

// docs/specs/RC7.md, section 1: per topic, in the topic's Settings,
// grouping on or off and the quiet time (5 to 60 minutes); an admin sets
// the default for new topics; Admin → Overview and the topic page show what
// grouping saved in the last day. On rc.6 none of it was there.

function html(node: ReactNode, data: [readonly unknown[], unknown][] = []): string {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } })
  for (const [k, v] of data) qc.setQueryData(k, v)
  const router = createMemoryRouter([{ path: '*', element: node }], { initialEntries: ['/x'] })
  return renderToStaticMarkup(
    <QueryClientProvider client={qc}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  )
}

const topic: Topic = {
  name: 'wazuh',
  display_name: '',
  visibility: 'private',
  retention_days: 30,
  created_at: 1,
  can_read: true,
  can_publish: true,
  subscribed: true,
  unread: 0,
  unread_urgent: 0,
  last_message_time: 0,
  muted_until: 0,
  min_priority: 1,
  can_manage: true,
  grouping: { repeats: true, quiet_minutes: 15 },
}

const inputs = (root: ReturnType<typeof parse>) => all(root, (e) => e.tag === 'input')
const byType = (root: ReturnType<typeof parse>, type: string) => inputs(root).filter((e) => e.attrs.type === type)
const label = (root: ReturnType<typeof parse>, words: string) => first(root, (e) => e.tag === 'label' && text(e) === words)

describe("a topic's Settings tab", () => {
  it('has Group repeats, on, and the quiet time, 5 to 60 minutes, with Save off as it opens', () => {
    const root = parse(html(<SettingsTab topic={topic} />))
    expect(label(root, 'Group repeats')).toBeDefined()
    const box = byType(root, 'checkbox')[0]
    expect(box.attrs.checked).toBeDefined()
    expect(text(first(root, (e) => e.attrs.id === box.attrs['aria-describedby']))).toMatch(/^A message with the title .* instead of alerting again\. Every message stays in the list\.$/)
    const quiet = inputs(root).find((e) => e.attrs.min === '5')!
    expect([quiet.attrs.max, quiet.attrs.value, quiet.attrs.disabled]).toEqual(['60', '15', undefined])
    expect(label(root, 'Quiet time')).toBeDefined()
    expect(text(root)).toContain('5 to 60. A repeat after this long without one alerts again.')
    const save = first(root, (e) => e.tag === 'button' && text(e) === 'Save')
    expect(save?.attrs.disabled).toBeDefined()
  })

  it('greys the quiet time out while grouping is off', () => {
    const root = parse(html(<SettingsTab topic={{ ...topic, grouping: { repeats: false, quiet_minutes: 30 } }} />))
    expect(byType(root, 'checkbox')[0].attrs.checked).toBeUndefined()
    const quiet = inputs(root).find((e) => e.attrs.min === '5')!
    expect([quiet.attrs.value, quiet.attrs.disabled]).toEqual(['30', ''])
  })

  it('shows no grouping to a server that has none (it would refuse the field)', () => {
    const root = parse(html(<SettingsTab topic={{ ...topic, grouping: undefined }} />))
    expect(label(root, 'Group repeats')).toBeUndefined()
  })

  it('takes whole minutes from 5 to 60', () => {
    for (const ok of ['5', '15', '60', ' 30 ']) expect(quietOk(ok), ok).toBe(true)
    for (const bad of ['', '4', '61', '7.5', 'ten', '-5']) expect(quietOk(bad), bad).toBe(false)
    expect(groupingOf({ repeats: false, quiet: '20' }, { repeats: true, quiet_minutes: 15 })).toEqual({ repeats: false, quiet_minutes: 20 })
    // Unreadable: Save is off, and nothing else of it changes.
    expect(groupingOf({ repeats: true, quiet: '' }, { repeats: true, quiet_minutes: 15 })).toEqual({ repeats: true, quiet_minutes: 15 })
  })
})

const settings: ConsoleSettings = {
  defaults: { retention_days: 30, visibility: 'private', can_create_topics: true, grouping: { repeats: true, quiet_minutes: 15 } },
  rate_limits: { locked: false, values: {} },
  messages: { file_size_limit: 1, total_size_limit: 1, visitor_size_limit: 1, visitor_daily_download: 1, attachment_expiry_hours: 168, max_delay_hours: 72, load_external_images: false },
  sign_in: { lock_after: 0, lock_choices: [900], browser_lifetime: 1, shared_lock_after: 1, shared_lifetime: 1, shared_away: 1 },
  https: { on: false, host: '', max_age: 1, here: 'notify.example.com' },
}

describe('Admin → Settings → New topics and people', () => {
  it('has the grouping new topics get, beside Keep messages', () => {
    const root = parse(html(<DefaultsForm s={settings} />))
    const labels = all(root, (e) => e.tag === 'label').map((e) => text(e))
    expect(labels).toEqual(['Keep messages', 'Without signing in', 'Group repeats', 'Quiet time', 'New people may create topics'])
    expect(text(root)).toContain('5 to 60. A repeat after this long without one alerts again. For topics made from now on.')
  })

  it('says it in the list of sections', () => {
    const now = (s: ConsoleSettings) => SETTINGS_SECTIONS.find((x) => x.id === 'topics-and-people')?.now(s)
    expect(now(settings)).toBe('Keep 30 days · Private · repeats grouped, quiet time 15 minutes · people may create topics')
    expect(now({ ...settings, defaults: { ...settings.defaults, grouping: { repeats: false, quiet_minutes: 15 } } })).toBe('Keep 30 days · Private · repeats not grouped · people may create topics')
  })
})

describe('what grouping saved in the last day', () => {
  const overview: Overview = {
    version: '1.0.0-rc.7',
    commit: '',
    built_at: '',
    started_at: 0,
    uptime_seconds: 60,
    database_bytes: 1024,
    users: 1,
    topics: 1,
    devices: { receiving: 4 },
    messages_24h: 376,
    messages_7d: 376,
    deliveries_24h: { received: 4 },
    deliveries_7d: { received: 4 },
    busiest: [],
    signed_in: { people: 1, sessions: 1 },
    grouping_24h: { repeats: 374, saved: 1496 },
  }

  it('is a figure on Admin → Overview: the alerts not made, and the repeats grouped', () => {
    const root = parse(html(<OverviewPage />, [[manageKeys.overview, overview]]))
    const card = all(root, (e) => (e.attrs.class ?? '').split(' ').includes('diag-card')).find((c) => text(c).startsWith('Grouping'))
    expect(all(card!, (e) => e.tag === 'span').map((e) => text(e))).toEqual(['Grouping', '1496 fewer alerts in the last 24 hours', '374 repeats grouped with the notification already showing'])
    const one = parse(html(<OverviewPage />, [[manageKeys.overview, { ...overview, grouping_24h: { repeats: 1, saved: 1 } }]]))
    expect(text(one)).toContain('1 fewer alert in the last 24 hours1 repeat grouped with the notification already showing')
  })

  it("is in a topic's header, when it grouped something", () => {
    expect(groupingDayText({ repeats: 374, saved: 1496 })).toBe('374 repeats grouped in the last 24 hours, 1496 fewer alerts')
    expect(groupingDayText({ repeats: 1, saved: 1 })).toBe('1 repeat grouped in the last 24 hours, 1 fewer alert')
  })
})
