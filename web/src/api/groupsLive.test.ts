// SPDX-License-Identifier: AGPL-3.0-only

import { MutationObserver, QueryClient } from '@tanstack/react-query'
import { afterEach, describe, expect, it } from 'vitest'
import type { Pages } from './cache.ts'
import { sendWith } from './client.ts'
import { markGroupRead } from './groupQueries.ts'
import { groupKey, openOn } from './groups.ts'
import { ingestDelete, ingestMessage, ingestRead } from './queries.ts'
import type { Message, Topic } from './types.ts'

// docs/specs/RC7.md, section 1, "In the app": the counter updates live
// through the stream, within RC6's spacing rules (nothing is asked for);
// a group counts once, as its newest; opening it marks all of it read.
// On rc.6 every repeat was a row of its own and counted one more unread:
// 375 rows, 375 unread.

const G = 9001
const FIRST = 1764770000

// The app counts a message once per page load (queries.ts counted): each
// test's tab has messages of its own.
let run = 0
const id = (n: number) => `r${run}fim${n}`

/** The n-th message of the group (1: its first), as the stream sends it: unread, with the group as it is then. */
const rep = (n: number, over: Partial<Message> = {}): Message => ({
  id: id(n),
  sequence_id: id(n),
  seq: G - 1 + n,
  time: FIRST + 7 * (n - 1),
  event: 'message',
  topic: 'wazuh',
  title: 'Integrity checksum changed.',
  message: `File: /srv/site-${n}.conf (modified)`,
  priority: 3,
  read: false,
  group: { seq: G, count: n, first: FIRST, last: FIRST + 7 * (n - 1) },
  ...over,
})

const other = (seq: number, over: Partial<Message> = {}): Message => ({ id: `o${seq}`, sequence_id: `o${seq}`, seq, time: FIRST - 100 + seq, event: 'message', topic: 'wazuh', message: `other ${seq}`, read: true, ...over })

const topic = { name: 'wazuh', subscribed: true, can_read: true, unread: 0, unread_urgent: 0, last_message_time: 0 } as Topic

const page = (...messages: Message[]): Pages => ({ pages: [{ messages, next: '' }], pageParams: [''] })

/** A tab with the inbox, the topic's list, its unread list and a search open, and the counts. */
function tab(opts: { lists?: boolean } = {}) {
  run++
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  qc.setQueryData(['topics'], [topic])
  qc.setQueryData(['topic', 'wazuh'], topic)
  if (opts.lists !== false) {
    qc.setQueryData(['messages', {}], page(other(1)))
    qc.setQueryData(['messages', { topic: 'wazuh' }], page(other(1)))
    qc.setQueryData(['messages', { topic: 'wazuh', unread: true }], page())
    qc.setQueryData(['messages', { q: 'passwd' }], page())
  }
  return qc
}

const rowsOf = (qc: QueryClient, f: object) => qc.getQueryData<Pages>(['messages', f])?.pages.flatMap((p) => p.messages) ?? []
const unread = (qc: QueryClient) => [qc.getQueryData<Topic[]>(['topics'])?.[0].unread, qc.getQueryData<Topic>(['topic', 'wazuh'])?.unread]
const invalidated = (qc: QueryClient, key: unknown[]) => qc.getQueryCache().find({ queryKey: key, exact: true })?.state.isInvalidated ?? false

afterEach(() => sendWith(() => Promise.reject(new Error('no request expected'))))

describe('a burst of 375 repeats, live', () => {
  it('is one row in every list that shows it, with the count, the last time, the newest text and unread', () => {
    const qc = tab()
    for (let n = 1; n <= 375; n++) ingestMessage(qc, rep(n))
    for (const f of [{}, { topic: 'wazuh' }, { topic: 'wazuh', unread: true }]) {
      const rows = rowsOf(qc, f).filter((m) => m.group)
      expect(rows.map((m) => [m.id, m.group?.count, m.group?.last, m.message, m.read]), JSON.stringify(f)).toEqual([
        [id(375), 375, FIRST + 7 * 374, 'File: /srv/site-375.conf (modified)', false],
      ])
    }
    // The group's row is first; the others stay.
    expect(rowsOf(qc, {}).map((m) => m.id)).toEqual([id(375), 'o1'])
  })

  it('counts once, as its newest: one unread, not 375', () => {
    const qc = tab()
    for (let n = 1; n <= 375; n++) ingestMessage(qc, rep(n))
    expect(unread(qc)).toEqual([1, 1])
  })

  it('counts once in a tab that holds no list of it (Admin → Overview), from the newest seen live', () => {
    const qc = tab({ lists: false })
    for (let n = 1; n <= 375; n++) ingestMessage(qc, rep(n))
    expect(unread(qc)).toEqual([1, 1])
    // Nothing was asked for: no count is stale.
    expect(invalidated(qc, ['topics'])).toBe(false)
    ingestRead(qc, { group: G, read: true })
    expect(unread(qc)).toEqual([0, 0])
  })

  it('makes the group unread again when a repeat comes after it was read, and counts it once', () => {
    const qc = tab()
    for (let n = 1; n <= 10; n++) ingestMessage(qc, rep(n))
    ingestRead(qc, { group: G, read: true })
    expect(unread(qc)).toEqual([0, 0])
    expect(rowsOf(qc, {})[0].read).toBe(true)
    for (let n = 11; n <= 20; n++) ingestMessage(qc, rep(n))
    expect(unread(qc)).toEqual([1, 1])
    expect(rowsOf(qc, {})[0]).toMatchObject({ id: id(20), read: false, group: { count: 20 } })
  })

  it('tells search results of the group their count, and adds no row to a search', () => {
    const qc = tab()
    qc.setQueryData(['messages', { q: 'passwd' }], page(rep(3, { read: true })))
    for (let n = 4; n <= 375; n++) ingestMessage(qc, rep(n))
    expect(rowsOf(qc, { q: 'passwd' }).map((m) => [m.id, m.group?.count])).toEqual([[id(3), 375]])
  })

  it("goes to the top of the group's own list when it is open, and the others carry the count", () => {
    const qc = tab()
    for (let n = 1; n <= 3; n++) ingestMessage(qc, rep(n))
    qc.setQueryData(groupKey(G), page(rep(3, { group: { seq: G, count: 3, first: FIRST, last: FIRST + 14 } }), rep(2), rep(1)))
    ingestMessage(qc, rep(4))
    const list = qc.getQueryData<Pages>(groupKey(G))?.pages[0].messages ?? []
    expect(list.map((m) => [m.id, m.group?.count])).toEqual([
      [id(4), 4],
      [id(3), 4],
      [id(2), 4],
      [id(1), 4],
    ])
  })

  it('leaves an open group on the message it was opened on, so its delivery lines and menu ask nothing again', () => {
    const qc = tab()
    for (let n = 1; n <= 3; n++) ingestMessage(qc, rep(n))
    qc.setQueryData(groupKey(G), page(rep(3), rep(2), rep(1)))
    // Opened on the third; the fourth arrives and becomes the list's row.
    ingestMessage(qc, rep(4))
    const row = rowsOf(qc, {})[0]
    expect(row.id).toBe(id(4))
    const shown = openOn(row, id(3), qc.getQueryData<Pages>(groupKey(G)))
    expect([shown.id, shown.message, shown.group?.count]).toEqual([id(3), 'File: /srv/site-3.conf (modified)', 4])
    // Closed and opened again, it is the newest.
    expect(openOn(row, null, qc.getQueryData<Pages>(groupKey(G))).id).toBe(id(4))
    // Gone from the group (deleted): the newest.
    expect(openOn(row, 'gone', qc.getQueryData<Pages>(groupKey(G))).id).toBe(id(4))
  })

  it('needs nothing asked to open a row that became a group of two while it was open', () => {
    const qc = tab()
    ingestMessage(qc, rep(1))
    ingestMessage(qc, rep(2))
    expect(qc.getQueryData<Pages>(groupKey(G))?.pages[0].messages.map((m) => m.id)).toEqual([id(2), id(1)])
  })

  it('is counted once when the compose answer and the stream both bring it', () => {
    const qc = tab()
    for (let n = 1; n <= 5; n++) ingestMessage(qc, rep(n))
    ingestMessage(qc, rep(6))
    ingestMessage(qc, rep(6))
    expect(unread(qc)).toEqual([1, 1])
    expect(rowsOf(qc, {}).filter((m) => m.group)).toHaveLength(1)
  })

  it('a repeat of a group this tab never saw asks for the counts (spaced), once', () => {
    const qc = tab({ lists: false })
    ingestMessage(qc, rep(40))
    expect(invalidated(qc, ['topics'])).toBe(true)
    qc.getQueryCache().find({ queryKey: ['topics'] })?.setState({ isInvalidated: false })
    for (let n = 41; n <= 60; n++) ingestMessage(qc, rep(n))
    expect(invalidated(qc, ['topics'])).toBe(false)
  })
})

describe('reading a group', () => {
  it('marks every message of it read in every list, and the counts once', () => {
    const qc = tab()
    for (let n = 1; n <= 3; n++) ingestMessage(qc, rep(n))
    qc.setQueryData(groupKey(G), page(rep(3), rep(2), rep(1)))
    qc.setQueryData(['messages', { q: 'passwd' }], page(rep(2)))
    qc.setQueryData(['message', id(1)], rep(1))
    ingestRead(qc, { group: G, read: true })
    expect(unread(qc)).toEqual([0, 0])
    expect(rowsOf(qc, {})[0]).toMatchObject({ id: id(3), read: true })
    expect(qc.getQueryData<Pages>(groupKey(G))?.pages[0].messages.every((m) => m.read)).toBe(true)
    expect(rowsOf(qc, { q: 'passwd' })[0].read).toBe(true)
    expect(qc.getQueryData<Message>(['message', id(1)])?.read).toBe(true)
    // The same event again (the server's echo of the app's own): nothing more.
    ingestRead(qc, { group: G, read: true })
    expect(unread(qc)).toEqual([0, 0])
  })

  it('an older message of it read or unread on its own leaves the counts', () => {
    const qc = tab()
    for (let n = 1; n <= 3; n++) ingestMessage(qc, rep(n))
    qc.setQueryData(groupKey(G), page(rep(3), rep(2), rep(1)))
    ingestRead(qc, { id: id(1), read: true })
    expect(unread(qc)).toEqual([1, 1])
    // The newest, on its own: the group's state.
    ingestRead(qc, { id: id(3), read: true })
    expect(unread(qc)).toEqual([0, 0])
  })

  it('posts …/group/read for the group, marking it read before the answer', async () => {
    const qc = tab()
    for (let n = 1; n <= 3; n++) ingestMessage(qc, rep(n))
    const asked: string[] = []
    sendWith((url, init) => {
      asked.push(`${init.method} ${url}`)
      return Promise.resolve(new Response(null, { status: 204 }))
    })
    const done = new MutationObserver(qc, markGroupRead(qc)).mutate({ message: rep(3), read: true })
    expect(unread(qc)).toEqual([0, 0])
    await done
    expect(asked).toEqual([`POST /api/v1/messages/${id(3)}/group/read`])
  })
})

describe('a message of a group deleted', () => {
  it('goes from the lists, and the lists that held its group are asked again for the next newest', () => {
    const qc = tab()
    for (let n = 1; n <= 3; n++) ingestMessage(qc, rep(n))
    qc.setQueryData(groupKey(G), page(rep(3), rep(2), rep(1)))
    ingestDelete(qc, { topic: 'wazuh', sequence_id: id(3) })
    expect(rowsOf(qc, {}).map((m) => m.id)).toEqual(['o1'])
    expect(qc.getQueryData<Pages>(groupKey(G))?.pages[0].messages.map((m) => m.id)).toEqual([id(2), id(1)])
    for (const key of [['messages', {}], ['messages', { topic: 'wazuh' }], groupKey(G)]) expect(invalidated(qc, [...key]), JSON.stringify(key)).toBe(true)
  })
})
