// SPDX-License-Identifier: AGPL-3.0-only

import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'
import { inboxTotals } from '../api/cache.ts'
import type { Topic } from '../api/types.ts'
import { UnreadLine } from './Inbox.tsx'

// The line under the inbox's title counts the topics that hold the unread
// messages, not every topic subscribed: "8 unread across 8 topics" when they
// sat on 5 (the RC1 last pass, item 5). The page draws
// <UnreadLine unread={totals.unread} topics={totals.withUnread} /> from
// inboxTotals; e2e/layout.spec.ts holds the page itself to /api/v1/topics.

const topic = (name: string, over: Partial<Topic> = {}): Topic => ({
  name,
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
  can_manage: false,
  ...over,
})

/** The inbox's header line, as the page draws it with these topics. */
function line(topics: Topic[]): { desktop: string; phone: string } {
  const t = inboxTotals(topics)
  const html = renderToStaticMarkup(<UnreadLine unread={t.unread} topics={t.withUnread} />)
  const text = (h: string) => h.replace(/<[^>]+>/g, '').replace(/\s+/g, ' ').trim()
  return { desktop: text(html), phone: text(html.replace(/<span class="hide-phone">.*?<\/span>/g, '')) }
}

describe("the inbox's unread line", () => {
  it('counts the topics that hold the unread messages', () => {
    // Eight subscribed topics; the eight unread sit on five of them. An
    // unsubscribed topic and one no longer readable count for nothing.
    const topics = [
      topic('alerts', { unread: 3 }),
      topic('backups', { unread: 1 }),
      topic('ci', { unread: 2 }),
      topic('nas', { unread: 1 }),
      topic('updates', { unread: 1 }),
      topic('cameras'),
      topic('printers'),
      topic('weather'),
      topic('elsewhere', { unread: 4, subscribed: false }),
      topic('gone', { unread: 4, can_read: false }),
    ]
    expect(line(topics)).toEqual({ desktop: '8 unread across 5 topics', phone: '8 unread' })
  })

  it('says "in 1 topic" for one, and nothing of topics when nothing is unread', () => {
    expect(line([topic('alerts', { unread: 3 }), topic('nas')]).desktop).toBe('3 unread in 1 topic')
    expect(line([topic('alerts', { unread: 1 })]).desktop).toBe('1 unread in 1 topic')
    expect(line([topic('alerts'), topic('nas')])).toEqual({ desktop: '0 unread', phone: '0 unread' })
  })
})
