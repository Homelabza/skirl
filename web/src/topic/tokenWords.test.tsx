// SPDX-License-Identifier: AGPL-3.0-only

import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { MemoryRouter } from 'react-router'
import { describe, expect, it } from 'vitest'
import { manageKeys } from '../api/manage.ts'
import { keys } from '../api/queries.ts'
import type { Token, Topic } from '../api/types.ts'
import { Connected, SenderSetup, SnippetView, TokenBox } from './SenderSetup.tsx'
import { SENDERS } from './senders.ts'
import { copyText, HELD, HELD_VALUE, type NoSecret, type Rendered, SNIPPETS, withoutPlaceholder } from './snippets.ts'
import { authParam, WAZUH_LEVEL, WEBHOOKS } from './webhookSnippets.ts'

// RC1, the owner's last pass, item 3: Connect's Docker steps said "put this
// in compose.yml" and the token's box "The snippet shows a placeholder",
// while nothing was drawn until a token existed. What holds the token is
// left out until there is a secret to fill in (no placeholder can be
// copied); the words now say so where it would be, and the token's box says
// what is drawn. Every sender, on Connect and on a topic's Send tab (both
// draw SenderSetup), with no token, with one whose secret was shown only
// once, and with a secret just made.

const ORIGIN = 'https://notify.example.com'
const REAL = 'tk_exampleexampleexampleexample1'
const TOPIC: Topic = {
  name: 'alerts', display_name: '', visibility: 'private', retention_days: 30, created_at: 1795660000, can_read: true, can_publish: true,
  subscribed: true, unread: 0, unread_urgent: 0, last_message_time: 0, muted_until: 0, min_priority: 1, can_manage: false,
}
const TOKEN: Token = { id: 7, user: 'ops', name: 'alerts-publish', prefix: 'tk_••••••••4f2a', topic: 'alerts', can_read: false, can_publish: true, created_at: 1795660000 }

const usesToken = (id: string) => SNIPPETS.find((s) => s.id === id)?.usesToken ?? true
const text = (html: string) => html.replace(/<[^>]+>/g, ' ').replace(/&#x27;|&#39;/g, "'").replace(/&quot;/g, '"').replace(/&amp;/g, '&').replace(/\s+/g, ' ')
const count = (hay: string, needle: string) => hay.split(needle).length - 1
/** The words around the boxes: what a command or file says inside its box is the tool's, not the page's. */
const prose = (html: string) => text(html.replace(/<pre[\s\S]*?<\/pre>/g, ' '))

function html(node: ReactNode, tokens: Token[] = []): string {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } })
  qc.setQueryData(keys.setup, { needs_admin: false, token_required: false, completed: true, base_url: ORIGIN })
  qc.setQueryData(manageKeys.tokens(TOPIC.name), tokens)
  return renderToStaticMarkup(
    <QueryClientProvider client={qc}>
      <MemoryRouter>{node}</MemoryRouter>
    </QueryClientProvider>,
  )
}

/** A sender's steps filled in as SenderSetup fills them (no events chosen). */
function filled(id: string, token: string): Rendered {
  const params = { server: ORIGIN, topic: TOPIC.name, token, username: 'ops' }
  const hook = WEBHOOKS.find((s) => s.id === id)
  if (hook) return hook.render({ ...params, events: '', template: 'generic', level: WAZUH_LEVEL })
  return (SNIPPETS.find((s) => s.id === id) ?? SNIPPETS[0]).render(params)
}

/** How many places a box or a value says why the token is left out. */
function heldPlaces(r: Rendered, why: NoSecret): number {
  if (r.kind === 'code') return r.held ? 1 : 0
  const value = (fs: { value: string }[] = []) => fs.filter((f) => f.value === HELD_VALUE[why]).length
  if (r.kind === 'fields') return value(r.fields)
  return r.steps.reduce((n, s) => n + (s.held ? 1 : 0) + value(s.fields), 0)
}

/** A step whose words lead into something ("…in compose.yml:") has it drawn after them. */
function dangling(r: Rendered): string[] {
  return r.kind === 'steps' ? r.steps.filter((s) => s.text.endsWith(':') && !s.code && !s.fields && !s.held).map((s) => s.text) : []
}

describe('what a sender’s setup says of its token matches what it draws', () => {
  for (const s of SENDERS) {
    const token = usesToken(s.id)

    it(`${s.id}, before any token`, () => {
      const h = html(<SenderSetup topic={TOPIC} pick={s.id} username="ops" admin />)
      const t = text(h)
      expect(h, 'no placeholder or masked token is drawn').not.toContain('•')
      expect(prose(h)).not.toMatch(/placeholder/i)
      const shown = token ? withoutPlaceholder(filled(s.id, 'tk_••••••••••••'), 'none') : filled(s.id, 'tk_••••••••••••')
      expect(dangling(shown), 'steps that point at nothing').toEqual([])
      if (!token) {
        expect(t).not.toContain('New token')
        expect(t).not.toContain(HELD.none)
        return
      }
      expect(t).toContain('Token None yet.')
      expect(t).not.toContain('Token in this example')
      expect(t).not.toContain('Rotate')
      // Every place that holds the token says why it is empty, and nothing else does.
      expect(heldPlaces(shown, 'none'), 'a sender that uses the token holds it somewhere').toBeGreaterThan(0)
      expect(count(t, HELD.none) + count(t, HELD_VALUE.none)).toBe(heldPlaces(shown, 'none'))
      expect(t).not.toContain(HELD.gone)
      expect(t).toContain('New token makes "alerts-publish" and fills its secret in above until you leave this page.')
    })

    it(`${s.id}, with a token whose secret was shown only once`, () => {
      const h = html(<SenderSetup topic={TOPIC} pick={s.id} username="ops" admin />, [TOKEN])
      const t = text(h)
      expect(h).not.toContain('•')
      expect(prose(h)).not.toMatch(/placeholder/i)
      if (!token) {
        expect(t).not.toContain('alerts-publish')
        return
      }
      const shown = withoutPlaceholder(filled(s.id, TOKEN.prefix), 'gone')
      expect(dangling(shown)).toEqual([])
      expect(t).toContain('Token alerts-publish Can publish to this topic only.')
      expect(t).not.toContain('Token in this example')
      expect(t).toContain('Its secret was shown only once, when it was made, so it is not filled in above.')
      expect(count(t, HELD.gone) + count(t, HELD_VALUE.gone)).toBe(heldPlaces(shown, 'gone'))
      expect(t).not.toContain(HELD.none)
      expect(t).not.toContain('None yet.')
    })

    // The secret lives in SenderSetup's state until the page is left, so a
    // static render cannot make one: its two parts are drawn as SenderSetup
    // draws them once New token answered (nothing is held then).
    it(`${s.id}, with the secret New token or Rotate just filled in`, () => {
      const r = filled(s.id, REAL)
      expect(withoutPlaceholder(r), 'a real token holds nothing back').toEqual(r)
      const t = text(
        html(
          <>
            <SnippetView rendered={r} label={s.label} why="none" />
            {token && <TokenBox topic={TOPIC.name} shown={TOKEN} filled busy={false} onRotate={() => {}} onNew={() => {}} />}
          </>,
        ),
      )
      for (const words of [HELD.none, HELD.gone, HELD_VALUE.none, HELD_VALUE.gone, 'None yet.']) expect(t).not.toContain(words)
      if (!token) return
      expect(copyText(r).includes(REAL) || copyText(r).includes(authParam(REAL)), 'the secret is in what is copied').toBe(true)
      expect(t).toContain('Token in this example alerts-publish')
      expect(t).toContain('The secret is filled in above until you leave this page.')
    })
  }

  it('a sender that already sends here says what its steps hold', () => {
    const seen = { template: 'wazuh', files_revision: 5, first_at: 1795660000, last_at: 1795669999 }
    const steps = filled('wazuh', REAL)
    const held = text(html(<Connected id="wazuh" label="Wazuh" seen={seen} steps={steps} held />))
    expect(held).toContain('what holds the token shows once New token or Rotate below fills in a secret.')
    const full = text(html(<Connected id="wazuh" label="Wazuh" seen={seen} steps={steps} held={false} />))
    expect(full).toContain('the steps below have this topic’s values and the token’s secret.')
    expect(full).not.toContain('shows once')
  })
})
