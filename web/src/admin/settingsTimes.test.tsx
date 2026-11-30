// SPDX-License-Identifier: AGPL-3.0-only

import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { createMemoryRouter, RouterProvider } from 'react-router'
import { describe, expect, it } from 'vitest'
import type { ConsoleSettings, SetupSettings } from '../api/types.ts'
import { GO_STYLE_TIME } from '../lib/duration.ts'
import { ServerSettings } from '../setup/ServerSettings.tsx'
import { AttachmentsForm, DelayForm } from './MessagesForm.tsx'
import { DefaultsForm, LimitsForm } from './SettingsForms.tsx'
import { SETTINGS_SECTIONS } from './settingsSections.ts'
import { SignInForm } from './SignInForm.tsx'

// RC1, the owner's review of PR 31, item 4. Under --no-rate-limit the
// rate-limit page is read-only and says where the limits were turned off;
// the other settings a start-time setting fixes show as text too. And every
// time on these pages reads as people write it, never as Go writes it.

const MB = 1024 * 1024

/** What the server answers (internal/api: rate-limit times as people write them). */
const VALUES: Record<string, string> = {
  'ratelimit.anonymous.request_burst': '60',
  'ratelimit.anonymous.request_replenish': '5 seconds',
  'ratelimit.anonymous.subscriptions': '30',
  'ratelimit.authenticated.request_burst': '600',
  'ratelimit.authenticated.request_replenish': '500 ms',
  'ratelimit.authenticated.subscriptions': '300',
  'ratelimit.authenticated.topic_creation_burst': '100',
  'ratelimit.authenticated.topic_creation_replenish': '1 minute',
  'ratelimit.failed_logins.limit': '10',
  'ratelimit.failed_logins.window': '10 minutes',
  'ratelimit.exempt': '',
}

const settings: ConsoleSettings = {
  defaults: { retention_days: 30, visibility: 'private', can_create_topics: true },
  rate_limits: { locked: false, values: VALUES },
  messages: {
    file_size_limit: 15 * MB,
    total_size_limit: 5 * 1024 * MB,
    visitor_size_limit: 100 * MB,
    visitor_daily_download: 500 * MB,
    attachment_expiry_hours: 168,
    max_delay_hours: 72,
    load_external_images: false,
  },
  sign_in: { lock_after: 900, lock_choices: [900, 3600, 28800, 86400, 604800], browser_lifetime: 2592000, shared_lock_after: 900, shared_lifetime: 28800, shared_away: 900 },
  https: { on: false, host: '', max_age: 31536000, here: 'notify.example.com' },
}

const off = (by?: string): ConsoleSettings => ({ ...settings, rate_limits: { locked: true, by, values: VALUES } })

function html(node: ReactNode): string {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } })
  const router = createMemoryRouter([{ path: '*', element: node }], { initialEntries: ['/admin/settings/x'] })
  return renderToStaticMarkup(
    <QueryClientProvider client={qc}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  )
}

/** The page's text, without its markup: what a reader sees, input values included. */
function text(markup: string): string {
  const values = [...markup.matchAll(/<input[^>]*\svalue="([^"]*)"/g)].map((m) => m[1])
  return `${markup.replace(/<[^>]+>/g, ' ')} ${values.join(' ')}`
    .replace(/&#x27;/g, "'")
    .replace(/&quot;/g, '"')
    .replace(/&amp;/g, '&')
    .replace(/\s+/g, ' ')
}


describe('Rate limits under --no-rate-limit', () => {
  it('is read-only: no field, no Save, and says where the limits were turned off and how to change it', () => {
    const page = html(<LimitsForm s={off('--no-rate-limit')} />)
    expect(page).not.toMatch(/<(input|textarea|select|button)\b/)
    expect(page).not.toMatch(/<form\b/)
    expect(page).not.toContain('>Save<')
    expect(text(page)).toContain('Rate limits are off. They were turned off when Skirl was started')
    expect(text(page)).toContain('Set on the command line (--no-rate-limit); change it there and restart Skirl.')
    // The numbers saved here, as text; failed sign-ins are still in force.
    for (const v of ['5 seconds', '500 ms', '1 minute', '10 minutes', '600']) expect(text(page)).toContain(v)
    expect(text(page)).toMatch(/Sign-in attempts · in force/)
    expect(text(page)).toMatch(/Signed out · off now/)
    expect(text(page)).toContain('Addresses without limits None')
    // "None" is a word, not an address: not in the code font (the walk-through).
    expect(page).not.toMatch(/<dd class="mono">None<\/dd>/)
    expect(page).toMatch(/<dd>None<\/dd>/)
  })

  it('names the variable when it came from the environment', () => {
    expect(text(html(<LimitsForm s={off('SKIRL_NO_RATE_LIMIT')} />))).toContain("Set with SKIRL_NO_RATE_LIMIT in Skirl's environment")
  })

  it('is a form with fields and Save when they are on, its times as people write them', () => {
    const page = html(<LimitsForm s={settings} />)
    expect(page).toContain('>Save<')
    expect((page.match(/<input\b/g) ?? []).length).toBe(Object.keys(VALUES).length)
    for (const v of ['5 seconds', '500 ms', '1 minute', '10 minutes']) expect(page).toContain(`value="${v}"`)
    expect(page).not.toContain('aria-invalid="true"')
  })

  it('marks a time it cannot read, and takes Go’s form as one it can', () => {
    const bad = html(<LimitsForm s={{ ...settings, rate_limits: { locked: false, values: { ...VALUES, 'ratelimit.failed_logins.window': '10' } } }} />)
    expect(bad).toContain('aria-invalid="true"')
    expect(text(bad)).toContain('Write a length of time such as 500 ms, 5 seconds, 10 minutes, 2 hours or 1 day.')
    const go = html(<LimitsForm s={{ ...settings, rate_limits: { locked: false, values: { ...VALUES, 'ratelimit.failed_logins.window': '10m0s' } } }} />)
    expect(go).not.toContain('aria-invalid="true"')
  })

  it('is Off (--no-rate-limit) in the list', () => {
    expect(SETTINGS_SECTIONS.find((s) => s.id === 'rate-limits')?.now(off('--no-rate-limit'))).toBe('Off (--no-rate-limit)')
  })
})

describe('the address and the proxy, fixed at start', () => {
  const setup = (over: Partial<Pick<SetupSettings, 'base_url' | 'proxy_enabled' | 'proxy_trusted'>>): SetupSettings => ({
    base_url: { value: 'https://notify.example.com', locked: false },
    proxy_enabled: { value: true, locked: false },
    proxy_trusted: { value: ['127.0.0.0/8', '::1'], locked: false },
    skipped: [],
    completed_at: 1,
    ...over,
  })

  it('shows what each is set to as text, with where it was set, and no control for it', () => {
    const all = html(
      <ServerSettings
        settings={setup({
          base_url: { value: 'https://notify.example.com', locked: true, by: 'SKIRL_BASE_URL' },
          proxy_enabled: { value: true, locked: true, by: '--behind-proxy' },
          proxy_trusted: { value: ['10.0.0.2'], locked: true, by: '--trusted-proxies' },
        })}
      />,
    )
    expect(all).not.toMatch(/<(input|textarea)\b/)
    expect(text(all)).toContain("Set with SKIRL_BASE_URL in Skirl's environment")
    expect(text(all)).toContain('Set on the command line (--behind-proxy, --trusted-proxies); change it there and restart Skirl.')

    // One of the two proxy settings fixed: that one as text, the other a control.
    const mode = html(<ServerSettings settings={setup({ proxy_enabled: { value: true, locked: true, by: '--behind-proxy' } })} />)
    expect(mode).not.toContain('type="checkbox"')
    expect(text(mode)).toContain('Reverse proxy On: Skirl believes its forwarded headers Set on the command line (--behind-proxy)')
    expect(mode).toMatch(/<textarea\b/)
    const list = html(<ServerSettings settings={setup({ proxy_trusted: { value: ['10.0.0.2'], locked: true, by: 'SKIRL_TRUSTED_PROXIES' } })} />)
    expect(list).not.toMatch(/<textarea\b/)
    expect(list).toContain('type="checkbox"')
    expect(text(list)).toContain("Trusted proxy addresses 10.0.0.2 Set with SKIRL_TRUSTED_PROXIES in Skirl's environment")
  })
})

describe('every time on the settings pages reads as people write it', () => {
  it('in the list and on each page', () => {
    const pages = [
      ...SETTINGS_SECTIONS.map((s) => s.now(settings)),
      ...SETTINGS_SECTIONS.map((s) => s.now(off('--no-rate-limit'))),
      text(html(<DefaultsForm s={settings} />)),
      text(html(<AttachmentsForm s={settings} />)),
      text(html(<DelayForm s={settings} />)),
      text(html(<SignInForm s={settings} />)),
      text(html(<LimitsForm s={settings} />)),
      text(html(<LimitsForm s={off('--no-rate-limit')} />)),
    ]
    for (const p of pages) expect(p).not.toMatch(GO_STYLE_TIME)
    expect(pages.join(' ')).toContain('kept 7 days')
    expect(pages.join(' ')).toContain('3 days')
    expect(pages.join(' ')).toContain('Lock after 15 minutes')
  })

  it('reads hours typed as a time in the hour fields, and says them back', () => {
    const typed = text(html(<DelayForm s={{ ...settings, messages: { ...settings.messages, max_delay_hours: 48 } }} />))
    expect(typed).toContain('2 days.')
  })
})
