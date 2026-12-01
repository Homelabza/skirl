// SPDX-License-Identifier: AGPL-3.0-only

import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { createMemoryRouter, RouterProvider } from 'react-router'
import { describe, expect, it } from 'vitest'
import type { QuietHours } from '../api/quiet.ts'
import { EMPTY_PARTS, type Template, type TemplateList } from '../api/templates.ts'
import type { ConsoleSettings, Person, SetupSettings, Topic, User } from '../api/types.ts'
import { HttpsForm } from '../admin/HttpsForm.tsx'
import { AttachmentsForm, DelayForm, ImagesForm } from '../admin/MessagesForm.tsx'
import { PersonPanel } from '../admin/PersonPanel.tsx'
import { DefaultsForm, LimitsForm } from '../admin/SettingsForms.tsx'
import { SignInForm } from '../admin/SignInForm.tsx'
import { TemplateEditor, type Draft } from '../admin/TemplateEditor.tsx'
import { QuietHoursSection } from '../components/QuietHoursSection.tsx'
import { ServerSettings } from '../setup/ServerSettings.tsx'
import { all, parse, text } from '../test/html.ts'
import { SettingsTab } from '../topic/SettingsTab.tsx'
import { unsaved } from './unsaved.ts'

// One rule for every Save in the app (web/src/lib/unsaved.ts): a Save is on
// only while what it would save differs from what is saved. Admin →
// Settings' New topics and people, Attachments, Scheduled delivery and
// Pictures were on as their pages opened, and saved the same values again;
// so were a topic's Settings, a person's details, Quiet hours, a template
// of this server's own and a built-in after Customise (which saved a copy
// the same as the built-in). Here each form is drawn as its page opens,
// with what the server answered, and every button of it whose name begins
// with Save must be off. The layout test checks the same on every route in
// a browser, a change turning each on and putting it back turning it off
// (e2e/saveButtons.ts), and its walk every Save one press brings up (a
// token's Rename, Customise on a built-in template).

describe('unsaved: what a Save would save, against what is saved', () => {
  it('is nothing while they are the same values, in any key order', () => {
    expect(unsaved({ a: 1, b: 'x', c: [1, 2] }, { c: [1, 2], b: 'x', a: 1 })).toBe(false)
    expect(unsaved({ a: 1, gone: undefined }, { a: 1 })).toBe(false)
    expect(unsaved(Number('030'), 30)).toBe(false)
    expect(unsaved('Ops '.trim(), 'Ops')).toBe(false)
  })

  it('is a change when any value differs, or cannot be read', () => {
    expect(unsaved({ a: 1, b: 'x' }, { a: 1, b: 'y' })).toBe(true)
    expect(unsaved({ a: 1 }, { a: 1, b: 2 })).toBe(true)
    expect(unsaved({ a: 1, b: 2 }, { a: 1, c: 2 })).toBe(true)
    expect(unsaved([1, 2], [2, 1])).toBe(true)
    expect(unsaved({ days: [1, 2] }, { days: [1, 2, 3] })).toBe(true)
    expect(unsaved(null, {})).toBe(true)
    // A number that is not one ("abc" days) is a change, never what is saved.
    expect(unsaved(Number('abc'), 30)).toBe(true)
    expect(unsaved({ days: Math.round(Number('x') * 2) }, { days: 30 })).toBe(true)
  })
})

const MB = 1024 * 1024
const settings: ConsoleSettings = {
  defaults: { retention_days: 30, visibility: 'private', can_create_topics: true },
  rate_limits: { locked: false, values: { 'ratelimit.anonymous.request_burst': '60', 'ratelimit.failed_logins.window': '10 minutes' } },
  messages: {
    file_size_limit: 15 * MB,
    total_size_limit: 5 * 1024 * MB,
    visitor_size_limit: 100 * MB,
    visitor_daily_download: 500 * MB,
    attachment_expiry_hours: 168,
    max_delay_hours: 72,
    load_external_images: false,
  },
  sign_in: { lock_after: 900, lock_choices: [900, 3600], browser_lifetime: 2592000, shared_lock_after: 900, shared_lifetime: 28800, shared_away: 900 },
  https: { on: false, host: '', max_age: 31536000, here: 'notify.example.com' },
}
const setup: SetupSettings = {
  base_url: { value: 'https://notify.example.com', locked: false },
  proxy_enabled: { value: true, locked: false },
  proxy_trusted: { value: ['127.0.0.0/8', '::1'], locked: false },
  skipped: [],
  completed_at: 1,
}
const me: User = { id: 1, username: 'ann', display_name: 'Ann', role: 'admin', can_create_topics: true, created_at: 1, disabled: false }
const person: Person = { ...me, id: 2, username: 'bo', display_name: 'Bo', role: 'member', last_login_at: 0, devices: {}, tokens: 0 }
const topic = { name: 'backups', display_name: 'Backups', visibility: 'private', retention_days: 30, messages: 3, can_manage: true } as Topic
const quiet: QuietHours = { enabled: true, from: '22:00', to: '07:00', days: [1, 2, 3, 4, 5], timezone: 'Europe/Berlin', min_priority: 5 }
const builtin: Template = { ...EMPTY_PARTS, name: 'github', title: '{{ .repository.name }}', message: '{{ .head_commit.message }}', builtin: true, custom: false }
const own: Template = { ...EMPTY_PARTS, name: 'deploys', title: '{{ .app }} {{ .status }}', message: '{{ .commit }}', builtin: false, custom: true }
const sample = { body: { status: 'firing' }, headers: {} }

/** A form as its page draws it, with what the server answered already in. */
function draw(node: ReactNode): string {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } })
  qc.setQueryData(['quiet-hours'], quiet)
  qc.setQueryData<TemplateList>(['admin', 'templates'], { templates: [builtin, own] })
  const router = createMemoryRouter([{ path: '*', element: node }], { initialEntries: ['/somewhere'] })
  return renderToStaticMarkup(
    <QueryClientProvider client={qc}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  )
}

const editor = (draft: Draft, readOnly = false) => <TemplateEditor draft={draft} readOnly={readOnly} onSaved={() => {}} onDeleted={() => {}} />

/** Every form with a Save, as its page opens. */
const FORMS: [string, () => ReactNode][] = [
  ['Admin → Settings → New topics and people', () => <DefaultsForm s={settings} />],
  ['Admin → Settings → Attachments', () => <AttachmentsForm s={settings} />],
  ['Admin → Settings → Scheduled delivery', () => <DelayForm s={settings} />],
  ['Admin → Settings → Pictures from other sites', () => <ImagesForm s={settings} />],
  ['Admin → Settings → Sign-in', () => <SignInForm s={settings} />],
  ['Admin → Settings → HTTPS only', () => <HttpsForm s={settings} />],
  ['Admin → Settings → Rate limits', () => <LimitsForm s={settings} />],
  ['Admin → Diagnostics: the address and the proxy', () => <ServerSettings settings={setup} />],
  ['Admin → People: a person opened', () => <PersonPanel person={person} me={me} lastAdmin={false} onGone={() => {}} />],
  ['a topic’s Settings tab', () => <SettingsTab topic={topic} />],
  ['Settings → Quiet hours', () => <QuietHoursSection ownPage />],
  ['Admin → Templates: one of this server’s own', () => editor({ name: 'deploys', parts: own, sample, isNew: false, builtin: false })],
  ['Admin → Templates: a built-in, Customise pressed', () => editor({ name: 'github', parts: builtin, sample, isNew: true, builtin: true })],
  ['Admin → Templates: new, from a built-in', () => editor({ name: '', parts: builtin, sample, isNew: true, builtin: false })],
  ['Admin → Templates: new', () => editor({ name: '', parts: EMPTY_PARTS, sample, isNew: true, builtin: false })],
]

describe('every Save, as its page opens, is off', () => {
  for (const [where, node] of FORMS) {
    it(where, () => {
      const saves = all(parse(draw(node())), (e) => e.tag === 'button' && /^Save\b/.test(text(e)))
      expect(saves.length, 'a Save on the page').toBeGreaterThan(0)
      for (const s of saves) expect(s.attrs, `"${text(s)}"`).toHaveProperty('disabled')
    })
  }

  it('a built-in template, read only, has no Save to be off', () => {
    expect(all(parse(draw(editor({ name: 'github', parts: builtin, sample, isNew: false, builtin: true }, true))), (e) => e.tag === 'button' && /^Save\b/.test(text(e)))).toEqual([])
  })
})
