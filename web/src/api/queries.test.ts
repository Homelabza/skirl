// SPDX-License-Identifier: AGPL-3.0-only

import { QueryClient, QueryObserver } from '@tanstack/react-query'
import { describe, expect, it } from 'vitest'
import type { Pages } from './cache.ts'
import { ingestDelete, ingestMessage, refetchIfStale, refetchMessages } from './queries.ts'
import type { Message, Topic } from './types.ts'

const msg = (seq: number): Message => ({ id: `m${seq}`, sequence_id: `m${seq}`, seq, time: 1000 + seq, event: 'message', topic: 'sync', message: `text ${seq}`, read: false })

describe('a live message during a list refetch', () => {
  it('is still in the list when the older answer arrives', async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const stored: Message[] = [msg(1)]
    let hold: Promise<void> | null = null
    const key = ['messages', {}]
    const obs = new QueryObserver<Pages>(qc, {
      queryKey: key,
      queryFn: async () => {
        // What the server holds when asked, newest first.
        const answer: Pages = { pages: [{ messages: [...stored].reverse(), next: '' }], pageParams: [''] } as unknown as Pages
        if (hold) await hold
        return answer
      },
    })
    const unsubscribe = obs.subscribe(() => {})
    await expect.poll(() => qc.getQueryData<Pages>(key)?.pages[0].messages.length).toBe(1)

    // A refetch is asked (a "topics" event), and its answer is held back.
    let release = () => {}
    hold = new Promise<void>((r) => (release = r))
    void qc.invalidateQueries({ queryKey: ['messages'] })
    hold = null // the next ask answers at once

    // Meanwhile the next message is stored and arrives live.
    stored.push(msg(2))
    ingestMessage(qc, msg(2))
    refetchIfStale(qc)
    release() // the older answer (without m2) lands now

    await expect.poll(() => qc.getQueryData<Pages>(key)?.pages[0].messages.map((m) => m.id)).toEqual(['m2', 'm1'])
    await new Promise((r) => setTimeout(r, 20))
    expect(qc.getQueryData<Pages>(key)?.pages[0].messages.map((m) => m.id)).toEqual(['m2', 'm1'])
    unsubscribe()
  })
})

/** A list whose answers can be held back, over messages the test stores. */
function heldList() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const stored: Message[] = [msg(1)]
  const key = ['messages', {}]
  const held: { release: () => void; hold: boolean } = { release: () => {}, hold: true }
  const obs = new QueryObserver<Pages>(qc, {
    queryKey: key,
    queryFn: async () => {
      const answer = { pages: [{ messages: [...stored].reverse(), next: '' }], pageParams: [''] } as unknown as Pages
      if (held.hold) {
        held.hold = false
        await new Promise<void>((r) => (held.release = r))
      }
      return answer
    },
  })
  const unsubscribe = obs.subscribe(() => {})
  const ids = () => qc.getQueryData<Pages>(key)?.pages[0].messages.map((m) => m.id)
  return { qc, stored, held, ids, unsubscribe }
}

describe("a list's first load, asked before a message was published", () => {
  it('is fetched again when the stream says hello', async () => {
    const { qc, stored, held, ids, unsubscribe } = heldList()
    // The first load is under way (it has read m1); m2 is published; the
    // stream opens after it, so m2 never comes live.
    stored.push(msg(2))
    refetchMessages(qc)
    held.release()
    await expect.poll(ids).toEqual(['m2', 'm1'])
    unsubscribe()
  })

  it('keeps a message that arrives live before the first answer', async () => {
    const { qc, stored, held, ids, unsubscribe } = heldList()
    stored.push(msg(2))
    ingestMessage(qc, msg(2)) // no list yet to put it in
    refetchIfStale(qc)
    held.release()
    await expect.poll(ids).toEqual(['m2', 'm1'])
    unsubscribe()
  })
})

describe('an update of a sequence', () => {
  const topic = { name: 'sync', subscribed: true, can_read: true, unread: 1, unread_urgent: 0, last_message_time: 0 } as Topic
  const setup = () => {
    const qc = new QueryClient()
    qc.setQueryData(['topics'], [topic])
    qc.setQueryData(['messages', { topic: 'sync' }], { pages: [{ messages: [{ ...msg(1), sequence_id: 'job' }], next: '' }], pageParams: [''] })
    return qc
  }
  const unread = (qc: QueryClient) => qc.getQueryData<Topic[]>(['topics'])?.[0].unread

  it('replaces the row, and unread follows the newest', () => {
    const qc = setup()
    ingestMessage(qc, { ...msg(2), sequence_id: 'job' })
    const rows = qc.getQueryData<Pages>(['messages', { topic: 'sync' }])?.pages[0].messages
    expect(rows?.map((m) => [m.id, m.updates])).toEqual([['m2', 1]])
    expect(unread(qc)).toBe(1)
  })

  it('counts one more unread when the version it replaces was read', () => {
    const qc = setup()
    qc.setQueryData<Pages>(['messages', { topic: 'sync' }], (d) => d && { ...d, pages: [{ messages: [{ ...msg(1), sequence_id: 'job', read: true }], next: '' }] })
    qc.setQueryData(['topics'], [{ ...topic, unread: 0 }])
    ingestMessage(qc, { ...msg(3), sequence_id: 'job' }) // (m2 is counted already, above)
    expect(unread(qc)).toBe(1)
  })

  it('a delete drops the rows', () => {
    const qc = setup()
    ingestDelete(qc, { topic: 'SYNC', sequence_id: 'job' })
    expect(qc.getQueryData<Pages>(['messages', { topic: 'sync' }])?.pages[0].messages).toEqual([])
  })
})
