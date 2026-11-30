// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from 'vitest'
import {
  applyCountToTopics,
  applyRead,
  applyReadToPages,
  filterParams,
  inboxTotals,
  insertMessage,
  matchesFilter,
  newMessageCountChange,
  normalizeFilter,
  type Pages,
  readCountChange,
  removeSequence,
} from './cache.ts'
import type { Message, Topic } from './types.ts'

const msg = (seq: number, over: Partial<Message> = {}): Message => ({
  id: `m${seq}`,
  sequence_id: `m${seq}`,
  seq,
  time: 1000 + seq,
  event: 'message',
  topic: 'alerts',
  message: `text ${seq}`,
  read: false,
  ...over,
})

const pages = (...ms: Message[][]): Pages => ({
  pages: ms.map((messages, i) => ({ messages, next: i < ms.length - 1 ? String(messages[messages.length - 1].seq) : '' })),
  pageParams: ms.map((_, i) => (i === 0 ? '' : 'x')),
})

const ids = (d: Pages | undefined) =>
  d?.pages
    .flatMap((p) => p.messages)
    .map((m) => `${m.id}${m.read ? '' : '*'}`)
    .join(',')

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

describe('filters', () => {
  it('normalise to one cache key per list', () => {
    expect(normalizeFilter({ topic: 'Alerts', unread: false, minPriority: 0, q: '  ' })).toEqual({ topic: 'alerts' })
    expect(normalizeFilter({ unread: true, minPriority: 4, q: ' disk ' })).toEqual({ unread: true, minPriority: 4, q: 'disk' })
    expect(filterParams({ topic: 'a', unread: true, minPriority: 4, q: 'x y' }, '42').toString()).toBe(
      'topic=a&unread=1&min_priority=4&q=x+y&before=42&limit=50',
    )
  })

  it('decide where a new message goes', () => {
    const urgent = msg(1, { priority: 5 })
    expect(matchesFilter(urgent, {})).toBe(true)
    expect(matchesFilter(urgent, { minPriority: 4 })).toBe(true)
    expect(matchesFilter(msg(2), { minPriority: 4 })).toBe(false) // no priority counts as 3
    expect(matchesFilter(msg(2), { topic: 'ALERTS' })).toBe(true)
    expect(matchesFilter(msg(2), { topic: 'other' })).toBe(false)
    expect(matchesFilter(msg(2, { read: true }), { unread: true })).toBe(false)
    expect(matchesFilter(msg(2), { q: 'text' })).toBe(false) // search lists are not live
  })
})

describe('new messages from the stream', () => {
  it('go to the top of the first page, once', () => {
    const d = pages([msg(5), msg(4)], [msg(3)])
    const once = insertMessage(d, msg(6))
    expect(ids(once)).toBe('m6*,m5*,m4*,m3*')
    expect(insertMessage(once, msg(6))).toBe(once)
    // Out of order (a slow event): still sorted by seq.
    expect(ids(insertMessage(pages([msg(9), msg(7)]), msg(8)))).toBe('m9*,m8*,m7*')
    expect(insertMessage(undefined, msg(1))).toBeUndefined()
  })

  it('count as unread in their topic', () => {
    const ts = [topic('alerts', { unread: 2, unread_urgent: 1, last_message_time: 10 }), topic('other')]
    const after = applyCountToTopics(ts, 'Alerts', newMessageCountChange(msg(3, { priority: 4, time: 20 })))
    expect(after?.[0]).toMatchObject({ unread: 3, unread_urgent: 2, last_message_time: 20 })
    expect(after?.[1]).toBe(ts[1])
    // Not subscribed: only the time moves.
    const notSub = applyCountToTopics([topic('alerts', { subscribed: false })], 'alerts', newMessageCountChange(msg(3, { time: 20 })))
    expect(notSub?.[0]).toMatchObject({ unread: 0, last_message_time: 20 })
  })
})

describe('read events', () => {
  it('change one message', () => {
    const d = pages([msg(3), msg(2)], [msg(1)])
    const read = applyReadToPages(d, { id: 'm2', read: true })
    expect(ids(read)).toBe('m3*,m2,m1*')
    expect(ids(applyReadToPages(read, { id: 'm2', read: false }))).toBe('m3*,m2*,m1*')
    // Nothing to change: the same object, so React does not re-render.
    expect(applyReadToPages(read, { id: 'm2', read: true })).toBe(read)
    expect(applyReadToPages(d, { id: 'nope', read: true })).toBe(d)
  })

  it('mark everything up to through, in one topic or all', () => {
    const d = pages([msg(5, { topic: 'other' }), msg(4), msg(3, { topic: 'Other' }), msg(2), msg(1)])
    expect(ids(applyReadToPages(d, { through: 4 }))).toBe('m5*,m4,m3,m2,m1')
    expect(ids(applyReadToPages(d, { topic: 'OTHER', through: 5 }))).toBe('m5,m4*,m3,m2*,m1*')
    // A mark-all never makes anything unread.
    expect(applyRead(msg(1, { read: true }), { through: 0 }).read).toBe(true)
  })

  it('move the counts only when the state really changes', () => {
    expect(readCountChange(msg(1, { priority: 5 }), true)).toEqual({ unread: -1, urgent: -1 })
    expect(readCountChange(msg(1, { read: true }), false)).toEqual({ unread: 1, urgent: 0 })
    expect(readCountChange(msg(1, { read: true }), true)).toEqual({ unread: 0, urgent: 0 })
    const ts = [topic('alerts', { unread: 1 })]
    expect(applyCountToTopics(ts, 'alerts', { unread: 0, urgent: 0 })).toBe(ts)
    expect(applyCountToTopics(ts, 'alerts', { unread: -5, urgent: -5 })?.[0]).toMatchObject({ unread: 0, unread_urgent: 0 })
  })
})

describe('inbox totals', () => {
  it('add up subscribed topics the user can read', () => {
    expect(
      inboxTotals([
        topic('a', { unread: 2, unread_urgent: 1 }),
        topic('b', { unread: 3 }),
        topic('c', { unread: 9, subscribed: false }),
        topic('d', { unread: 9, can_read: false }),
      ]),
    ).toEqual({ unread: 5, urgent: 1, subscribed: 2, withUnread: 2 })
    expect(inboxTotals(undefined)).toEqual({ unread: 0, urgent: 0, subscribed: 0, withUnread: 0 })
  })
})

describe('sequences', () => {
  const v = (seq: number, sid: string, over: Partial<Message> = {}) => msg(seq, { sequence_id: sid, ...over })
  const ids = (d: Pages | undefined) => d?.pages.flatMap((p) => p.messages.map((m) => m.id))

  it('shows one row per sequence: a newer version takes the place of the one shown', () => {
    const d = pages([v(5, 'job'), msg(4), v(3, 'other')])
    const out = insertMessage(d, v(9, 'job'))
    expect(ids(out)).toEqual(['m9', 'm4', 'm3'])
    expect(out?.pages[0].messages[0].updates).toBe(1)
    // Twice: the count goes on from the version replaced.
    expect(insertMessage(out, v(10, 'job'))?.pages[0].messages[0].updates).toBe(2)
  })

  it('replaces a version on a later page too, and ignores an older one', () => {
    const d = pages([msg(8)], [v(2, 'job', { updates: 3 })])
    const out = insertMessage(d, v(9, 'job'))
    expect(ids(out)).toEqual(['m9', 'm8'])
    expect(out?.pages[0].messages[0].updates).toBe(4)
    expect(insertMessage(out, v(7, 'job'))).toBe(out)
  })

  it('compares topics without case, and keeps sequences of other topics apart', () => {
    const d = pages([v(5, 'job', { topic: 'Alerts' }), v(4, 'job', { topic: 'other' })])
    expect(ids(insertMessage(d, v(9, 'job')))).toEqual(['m9', 'm4'])
  })

  it('a delete drops every version of the sequence, in that topic only', () => {
    const d = pages([v(5, 'job'), msg(4)], [v(2, 'job'), v(1, 'job', { topic: 'other' })])
    const out = removeSequence(d, 'ALERTS', 'job')
    expect(ids(out)).toEqual(['m4', 'm1'])
    expect(removeSequence(out, 'alerts', 'job')).toBe(out)
  })
})
