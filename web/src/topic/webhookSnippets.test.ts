// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from 'vitest'
import { DOCKER_EVENT_GROUPS } from './dockerCompanion.ts'
import { copyText, NO_TOKEN, type Rendered, SNIPPETS, withoutPlaceholder } from './snippets.ts'
import {
  authParam,
  eventsParam,
  groupsOf,
  TOOL_EVENTS,
  type ToolEvent,
  WAZUH_LEVELS,
  WEBHOOKS,
  type WebhookId,
  type WebhookParams,
  webhookURL,
} from './webhookSnippets.ts'

const p: WebhookParams = { server: 'https://notify.example.com', topic: 'alerts', token: 'tk_abc', username: 'ann', events: '' }

describe('webhook snippets', () => {
  it('has the entries docs/specs/M6c.md and T1b.md name, each sending to its built-in template', () => {
    expect(WEBHOOKS.map((s) => s.id)).toEqual(['grafana', 'alertmanager', 'wazuh', 'docker', 'github', 'gitea', 'gitlab', 'slack', 'discord', 'webhook'])
    for (const s of WEBHOOKS.filter((x) => x.template && x.id !== 'docker')) {
      expect(copyText(s.render(p)), s.id).toContain(`https://notify.example.com/alerts?template=${s.template}`)
    }
    // The companion is given the topic's address and adds ?template=docker&events= itself.
    expect(copyText(WEBHOOKS.find((s) => s.id === 'docker')?.render(p) ?? { kind: 'fields', fields: [] })).toContain('SKIRL_URL: https://notify.example.com/alerts\n')
  })

  it('puts the token in a header where the sender can send one, else in ?auth=', () => {
    for (const s of WEBHOOKS.filter((x) => x.template)) {
      const text = copyText(s.render(p))
      if (s.auth === 'header') {
        expect(text, s.id).toContain('tk_abc')
        expect(text, s.id).not.toContain('auth=')
      } else {
        expect(text, s.id).toContain(`&auth=${authParam('tk_abc')}`)
        expect(text, s.id).not.toContain('tk_abc')
      }
    }
  })

  it("writes ?auth= as ntfy reads it: unpadded URL-safe base64 of the whole header value", () => {
    expect(authParam('tk_abc')).toBe('QmVhcmVyIHRrX2FiYw')
    expect(atob(authParam('tk_abc'))).toBe('Bearer tk_abc')
    expect(authParam('tk_??>')).not.toMatch(/[+/=]/)
    expect(authParam(NO_TOKEN)).not.toContain('tk_')
  })

  it('adds ?events= only when the choice differs from the defaults', () => {
    const events = [
      { id: 'ci_failed', default: true },
      { id: 'ci_passed', default: true },
      { id: 'star', default: false },
    ]
    expect(eventsParam(events, new Set(['ci_failed', 'ci_passed']))).toBe('')
    expect(eventsParam(events, new Set(['ci_failed']))).toBe('ci_failed')
    expect(eventsParam(events, new Set(['ci_failed', 'ci_passed', 'star']))).toBe('ci_failed,ci_passed,star')
    expect(webhookURL({ ...p, events: 'ci_failed' }, 'github', 'url')).toBe(`https://notify.example.com/alerts?template=github&events=ci_failed&auth=${authParam('tk_abc')}`)
  })
})

describe('the Wazuh steps', () => {
  const wazuh = WEBHOOKS.find((s) => s.id === 'wazuh')
  const steps = (token: string, level?: number) => {
    const r = wazuh?.render({ ...p, token, level })
    if (r?.kind !== 'steps') throw new Error('no steps')
    return r.steps
  }
  const real = 'tk_exampleexampleexampleexample1'
  /** Whether a step's command is custom-skirl with this flag (the script itself mentions them too). */
  const runs = (s: { code?: { text: string } }, flag: string) => s.code?.text.startsWith(`/var/ossec/integrations/custom-skirl ${flag}`) ?? false

  it('never shows a command with a placeholder or a masked token in it', () => {
    // NO_TOKEN before New token; a list's masked form once one exists but its secret is gone.
    for (const token of [NO_TOKEN, 'tk_••••••••4f2a']) {
      for (const s of steps(token)) expect(s.code?.text ?? '', s.text).not.toContain('•')
      expect(steps(token).some((s) => runs(s, '--configure')), token).toBe(false)
    }
    expect(steps(real).filter((s) => runs(s, '--configure'))).toHaveLength(1)
  })

  it('never appends to ossec.conf: --configure replaces the custom-skirl block', () => {
    for (const level of WAZUH_LEVELS) {
      for (const s of steps(real, level)) expect(s.code?.text ?? '', s.text).not.toMatch(/>>\s*\S*ossec\.conf/)
    }
    const conf = steps(real).find((s) => runs(s, '--configure'))
    expect(conf?.code?.text).toContain(`<api_key>${real}</api_key>`)
    expect(conf?.code?.text).toContain('<hook_url>https://notify.example.com/alerts?template=wazuh</hook_url>')
  })

  it('checks the setup and the connection before the test alert, each showing what it prints', () => {
    const all = steps(real)
    const at = (flag: string) => all.findIndex((s) => runs(s, flag))
    const restart = all.findIndex((s) => s.code?.text === 'systemctl restart wazuh-manager')
    const test = all.findIndex((s) => s.code?.text.includes('active-responses.log'))
    expect(at('--configure')).toBeGreaterThan(-1)
    expect(at('--configure')).toBeLessThan(restart)
    expect(restart).toBeLessThan(at('--check-setup'))
    expect(at('--check-setup')).toBeLessThan(at('--check-connection'))
    expect(at('--check-connection')).toBeLessThan(test)
    const setup = all.find((s) => runs(s, '--check-setup'))
    expect(setup?.prints?.split('\n')).toEqual([
      'files: revision 6',
      'ossec.conf: one custom-skirl block',
      'address: https://notify.example.com/alerts',
      'token: a Skirl token',
      'certificates: /etc/ssl/certs/ca-certificates.crt',
      "wazuh-integratord: Enabling integration for: 'custom-skirl'",
      'OK',
    ])
    expect(all.find((s) => runs(s, '--check-connection'))?.prints).toMatch(/^OK: Skirl took the sample alert \(https:\/\/notify\.example\.com\/alerts\)/)
  })
})

describe('no placeholder token can be copied, from any sender', () => {
  const real = 'tk_exampleexampleexampleexample1'
  const all = (token: string): [string, Rendered][] => [
    ...SNIPPETS.map((s): [string, Rendered] => [s.id, s.render({ ...p, token })]),
    ...WEBHOOKS.map((s): [string, Rendered] => [s.id, s.render({ ...p, token })]),
  ]
  /** Everything a copy button copies, and every value on screen. */
  const copyable = (r: Rendered) =>
    r.kind === 'code'
      ? [r.text]
      : r.kind === 'fields'
        ? r.fields.map((f) => f.value)
        : r.steps.flatMap((s) => [s.code?.text ?? '', ...(s.fields ?? []).map((f) => f.value)])

  it('before a token exists (the placeholder) and when its secret is gone (the masked form)', () => {
    for (const token of [NO_TOKEN, 'tk_••••••••4f2a']) {
      for (const [id, r] of all(token)) {
        const shown = withoutPlaceholder(r)
        for (const text of copyable(shown)) expect(text, `${id} with ${token}`).not.toContain('•')
        expect(copyText(shown), id).not.toContain('•')
      }
    }
  })

  it('changes nothing once the token is real', () => {
    for (const [id, r] of all(real)) {
      expect(withoutPlaceholder(r), id).toEqual(r)
      expect(copyText(r), id).not.toContain('•')
    }
  })

  it('keeps the step and marks its file held, for a box that says why (RC1, item 3)', () => {
    const docker = WEBHOOKS.find((s) => s.id === 'docker')?.render({ ...p, token: NO_TOKEN })
    const shown = docker && withoutPlaceholder(docker)
    if (docker?.kind !== 'steps' || shown?.kind !== 'steps') throw new Error('steps')
    expect(shown.steps[0].code).toBeUndefined()
    expect(shown.steps[0].held).toBe('yaml')
    // Its words are the ones it has with a token: the box is where "this" is.
    expect(shown.steps[0].text).toBe(docker.steps[0].text)
    expect(shown.steps[0].text).toMatch(/put this in compose\.yml:$/)
    // The steps without the token stay: starting it, checking it.
    expect(shown.steps.find((s) => s.code?.text === 'docker compose up -d')).toBeTruthy()
    const curl = SNIPPETS[0].render({ ...p, token: NO_TOKEN })
    expect(withoutPlaceholder(curl)).toEqual({ kind: 'code', language: 'shell', text: '', held: true })
  })
})

// docs/specs/T2.md, section 4: Docker's tick boxes are two labelled groups,
// Problems (on by default) and Activity (off), together every event of the
// docker template once, in its order; another sender has one list.
describe('event groups', () => {
  const yml = Object.values(import.meta.glob<string>('../../../internal/tmpl/builtin/docker.yml', { query: '?raw', import: 'default', eager: true }))[0] ?? ''
  const events = [...yml.matchAll(/^ {2}- \{id: ([a-z_]+), +label: "([^"]+)", +default: (true|false)\}$/gm)].map((m) => ({ id: m[1], label: m[2], default: m[3] === 'true' }))

  it('groups every Docker event once: the problems on, the activity off', () => {
    expect(events.length).toBeGreaterThanOrEqual(9)
    const groups = WEBHOOKS.find((s) => s.id === 'docker')?.eventGroups ?? []
    expect(groups.map((g) => g.label)).toEqual(['Problems', 'Activity'])
    expect(groups.flatMap((g) => g.events)).toEqual(events.map((e) => e.id))
    const on = (id: string) => events.find((e) => e.id === id)?.default
    expect(groups[0].events.every(on)).toBe(true)
    expect(groups[1].events.some(on)).toBe(false)
    expect(groups[1].note).toBe('Things you or your tools do on purpose; turn these on for a full record.')
    expect(events.find((e) => e.id === 'restarted')?.label).toBe('Restarted')
    expect(events.find((e) => e.id === 'updated')?.label).toBe('Recreated from a different image')
  })

  it('shows an event no group names, last, rather than hiding it', () => {
    const groups = groupsOf([...events, { id: 'new_one', label: 'New', default: false }], DOCKER_EVENT_GROUPS)
    expect(groups.map((g) => g.label)).toEqual(['Problems', 'Activity', ''])
    expect(groups[2].events.map((e) => e.id)).toEqual(['new_one'])
    expect(groupsOf(events, undefined)).toEqual([{ label: '', events }])
  })
})

// docs/specs/T3.md, item 17: the boxes the steps say to tick in the tool are
// exactly those whose events the template takes by default; a box for events
// that are off is under Optional, naming the tick box it needs in Skirl.
describe('the events the code hosts are told to send', () => {
  const ymls = import.meta.glob<string>('../../../internal/tmpl/builtin/{github,gitea,gitlab}.yml', { query: '?raw', import: 'default', eager: true })
  const eventsOf = (id: string) =>
    [...(Object.entries(ymls).find(([k]) => k.endsWith(`/${id}.yml`))?.[1] ?? '').matchAll(/^ {2}- \{id: ([a-z_]+), +label: "([^"]+)", +default: (true|false)\}$/gm)].map(
      (m) => ({ id: m[1], label: m[2], default: m[3] === 'true' }),
    )
  const stepsOf = (id: WebhookId, events = '') => {
    const r = WEBHOOKS.find((s) => s.id === id)?.render({ ...p, events })
    if (r?.kind !== 'steps') throw new Error(`${id}: no steps`)
    return r.steps
  }
  const ticked = (id: WebhookId, events = '') => (stepsOf(id, events).flatMap((s) => s.fields ?? []).find((f) => f.label === 'Events')?.value ?? '').split(', ')
  const optional = (id: WebhookId, events = '') => stepsOf(id, events).find((s) => s.text.startsWith('Optional'))?.text ?? ''

  it('GitHub: Stars is not among the boxes to tick, since the star event is off by default', () => {
    expect(eventsOf('github').find((e) => e.id === 'star')?.default).toBe(false)
    expect(ticked('github')).not.toContain('Stars')
    expect(optional('github')).toContain('Stars')
    expect(optional('github')).toContain('New star')
  })

  for (const id of ['github', 'gitea', 'gitlab'] as const) {
    it(`${id}: ticks exactly the boxes for events on by default; the rest are Optional, with Skirl's box`, () => {
      const events = eventsOf(id)
      expect(events.length, `${id}.yml's events`).toBeGreaterThan(5)
      const boxes = TOOL_EVENTS[id]
      // Every event of the template comes with one of the tool's boxes (GitHub's ping with any).
      const carried = new Set(boxes.flatMap((b) => b.events))
      for (const e of events.filter((x) => x.id !== 'ping')) expect(carried.has(e.id), `${id}: no box sends ${e.id}`).toBe(true)
      for (const ev of carried) expect(events.some((e) => e.id === ev), `${id}: ${ev} is not the template's`).toBe(true)
      const isOn = (b: ToolEvent) => b.events.some((ev) => events.find((e) => e.id === ev)?.default)
      expect(ticked(id)).toEqual(boxes.filter(isOn).map((b) => b.box))
      const rest = boxes.filter((b) => !isOn(b))
      if (rest.length === 0) expect(optional(id)).toBe('')
      for (const b of rest) {
        expect(optional(id)).toContain(b.box)
        for (const ev of b.events) expect(optional(id)).toContain(events.find((e) => e.id === ev)?.label ?? ev)
      }
      // Ticked in Skirl, an optional box moves into the list to tick.
      if (rest.length > 0) {
        const all = events.map((e) => e.id).join(',')
        expect(ticked(id, all)).toEqual(boxes.map((b) => b.box))
        expect(optional(id, all)).toBe('')
      }
    })
  }
})
