// SPDX-License-Identifier: AGPL-3.0-only

import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { renderToStaticMarkup } from 'react-dom/server'
import { MemoryRouter } from 'react-router'
import { describe, expect, it } from 'vitest'
import { keys } from '../api/queries.ts'
import type { Topic } from '../api/types.ts'
import { SendTab } from './SendTab.tsx'
import { reachText } from './topicLib.ts'

// RC1, the owner's last pass, item 2: a topic notified only from 4 High said
// "0 devices subscribed", while Admin → Topics showed its subscriber: the
// count was of the devices a message of priority 3 would be pushed to. The
// server now says the devices subscribed (the topic's header) and, apart,
// how many of them a message sent now is pushed to at each priority, which
// the Send tab says beside its test message (internal/api's
// TestOverviewAndDeliveryLog holds the server to it).

const ORIGIN = 'https://notify.example.com'

function topic(over: Partial<Topic>): Topic {
  return {
    name: 'nas', display_name: '', visibility: 'private', retention_days: 30, created_at: 1795660000, can_read: true, can_publish: true,
    subscribed: true, unread: 0, unread_urgent: 0, last_message_time: 0, muted_until: 0, min_priority: 4, can_manage: true, ...over,
  }
}

/** The Send tab's text, as it is drawn. */
function sendTab(t: Topic): string {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } })
  qc.setQueryData(keys.setup, { needs_admin: false, token_required: false, completed: true, base_url: ORIGIN })
  qc.setQueryData(keys.topic(t.name), t)
  const html = renderToStaticMarkup(
    <QueryClientProvider client={qc}>
      <MemoryRouter>
        <SendTab topic={t} username="ops" admin asked={null} />
      </MemoryRouter>
    </QueryClientProvider>,
  )
  return html.replace(/<[^>]+>/g, ' ').replace(/\s+/g, ' ')
}

describe('how many devices a topic reaches', () => {
  it('the walk-through’s nas: one device subscribed, notified from 4 High, so the test (3 Default) reaches none', () => {
    const t = sendTab(topic({ devices: 1, notified: [0, 0, 0, 1, 1] }))
    expect(t).toContain('1 device subscribed. Notified now: 1 from 4 High, so a test (3 Default) reaches none.')
    expect(t).not.toContain('No subscribed device')
    expect(t).not.toContain('Goes to')
  })

  it('says each priority from which more are notified, and what the test reaches', () => {
    expect(reachText(3, [1, 1, 2, 2, 3])).toBe('3 devices subscribed. Notified now: 1 from 1 Min, 2 from 3 Default, 3 from 5 Urgent, so a test (3 Default) reaches 2.')
    expect(reachText(2, [0, 0, 2, 2, 2])).toBe('2 devices subscribed. Notified now: 2 from 3 Default, so a test (3 Default) reaches 2.')
  })

  it('every device notified at every priority, none subscribed, all muted, and no push', () => {
    expect(reachText(2, [2, 2, 2, 2, 2])).toBe('Goes to 2 subscribed devices.')
    expect(reachText(1, [1, 1, 1, 1, 1])).toBe('Goes to 1 subscribed device.')
    expect(reachText(0, [0, 0, 0, 0, 0])).toBe('No device is subscribed to it yet.')
    expect(reachText(1, [0, 0, 0, 0, 0])).toBe('1 device subscribed, and none is notified now at any priority, so a test reaches none.')
    expect(reachText(undefined, undefined)).toBe('')
    expect(sendTab(topic({ devices: 2, notified: [2, 2, 2, 2, 2] }))).toContain('Goes to 2 subscribed devices.')
  })
})
