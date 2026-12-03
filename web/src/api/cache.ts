// SPDX-License-Identifier: AGPL-3.0-only

// Pure updates of cached server state, applied when the event stream (or
// the user's own action) reports a change. Kept free of React and of the
// query client so they can be tested on their own.

import { effectivePriority, URGENT_FROM } from '../lib/priority.ts'
import { groupRow, refreshGroup } from './groups.ts'
import type { Message, MessagePage, ReadEvent, Topic } from './types.ts'

/** What a message list shows. Topic names compare case-insensitively. */
export type MessageFilter = {
  topic?: string
  unread?: boolean
  minPriority?: number
  q?: string
}

export function normalizeFilter(f: MessageFilter): MessageFilter {
  const out: MessageFilter = {}
  if (f.topic) out.topic = f.topic.toLowerCase()
  if (f.unread) out.unread = true
  if (f.minPriority && f.minPriority > 1) out.minPriority = f.minPriority
  const q = f.q?.trim()
  if (q) out.q = q
  return out
}

export function filterParams(f: MessageFilter, before?: string, limit = 50): URLSearchParams {
  const p = new URLSearchParams()
  if (f.topic) p.set('topic', f.topic)
  if (f.unread) p.set('unread', '1')
  if (f.minPriority) p.set('min_priority', String(f.minPriority))
  if (f.q) p.set('q', f.q)
  if (before) p.set('before', before)
  p.set('limit', String(limit))
  return p
}

/** TanStack Query's infinite data, as far as these functions need it. */
export type Pages = { pages: MessagePage[]; pageParams: unknown[] }

/**
 * Whether a new message belongs at the top of a list. Search results are
 * not updated live: the server decides what matches.
 */
export function matchesFilter(m: Message, f: MessageFilter): boolean {
  if (f.q) return false
  if (f.topic && f.topic.toLowerCase() !== m.topic.toLowerCase()) return false
  if (f.unread && m.read) return false
  if (f.minPriority && effectivePriority(m.priority) < f.minPriority) return false
  return true
}

export function hasMessage(data: Pages | undefined, id: string): Message | undefined {
  for (const p of data?.pages ?? []) {
    const m = p.messages.find((x) => x.id === id)
    if (m) return m
  }
  return undefined
}

/** Whether m is of sequence sid in topic. */
export function inSequence(m: Message, topic: string, sid: string): boolean {
  return m.sequence_id === sid && m.topic.toLowerCase() === topic.toLowerCase()
}

/** Another version of m's sequence in the list, if one is there. */
export function otherVersion(data: Pages | undefined, m: Message): Message | undefined {
  for (const p of data?.pages ?? []) {
    const v = p.messages.find((x) => x.id !== m.id && inSequence(x, m.topic, m.sequence_id))
    if (v) return v
  }
  return undefined
}

/**
 * Adds m to the first page, newest first, unless it is there already. A
 * list shows one message per sequence (docs/specs/M6b.md, section 3): a
 * newer version takes the place of the one shown, counting it as an
 * update; an older one is not shown. It shows one row per repeats group
 * too (RC7): a newer message of the group takes its row's place, with the
 * group's count, last time and its own text and read state.
 */
export function insertMessage(data: Pages | undefined, m: Message): Pages | undefined {
  if (!data || data.pages.length === 0) return data
  if (hasMessage(data, m.id)) return m.group ? refreshGroup(data, m.group) : data
  const version = otherVersion(data, m)
  const prev = version ?? groupRow(data, m)
  if (prev && prev.seq > m.seq) return m.group ? refreshGroup(data, m.group) : data
  let pages = data.pages
  let next = m
  if (prev) {
    if (version) next = { ...m, updates: Math.max(m.updates ?? 0, (prev.updates ?? 0) + 1) }
    pages = pages.map((p) => ({ ...p, messages: p.messages.filter((x) => x.id !== prev.id) }))
  }
  const [first, ...rest] = pages
  const messages = [...first.messages, next].sort((a, b) => b.seq - a.seq)
  return { ...data, pages: [{ ...first, messages }, ...rest] }
}

/** The list without sequence sid of topic (a delete). */
export function removeSequence(data: Pages | undefined, topic: string, sid: string): Pages | undefined {
  if (!data) return data
  let changed = false
  const pages = data.pages.map((p) => {
    const messages = p.messages.filter((m) => !inSequence(m, topic, sid))
    if (messages.length === p.messages.length) return p
    changed = true
    return { ...p, messages }
  })
  return changed ? { ...data, pages } : data
}

/** The message as a read event leaves it (the same object if untouched). */
export function applyRead(m: Message, ev: ReadEvent): Message {
  // Every message of a group (RC7).
  if (ev.group !== undefined) return m.group?.seq === ev.group && m.read !== ev.read ? { ...m, read: ev.read } : m
  if (ev.id !== undefined) {
    return m.id === ev.id && m.read !== ev.read ? { ...m, read: ev.read } : m
  }
  const inTopic = !ev.topic || ev.topic.toLowerCase() === m.topic.toLowerCase()
  return inTopic && !m.read && m.seq <= ev.through ? { ...m, read: true } : m
}

export function applyReadToPages(data: Pages | undefined, ev: ReadEvent): Pages | undefined {
  if (!data) return data
  let changed = false
  const pages = data.pages.map((p) => {
    const messages = p.messages.map((m) => {
      const n = applyRead(m, ev)
      if (n !== m) changed = true
      return n
    })
    return changed ? { ...p, messages } : p
  })
  return changed ? { ...data, pages } : data
}

export type CountChange = { unread: number; urgent: number; time?: number }

/** What a message's read state changing does to its topic's counts. */
export function readCountChange(m: Message, read: boolean): CountChange {
  if (m.read === read) return { unread: 0, urgent: 0 }
  const d = read ? -1 : 1
  return { unread: d, urgent: effectivePriority(m.priority) >= URGENT_FROM ? d : 0 }
}

/** What a new message does to its topic's counts. */
export function newMessageCountChange(m: Message): CountChange {
  const urgent = effectivePriority(m.priority) >= URGENT_FROM
  return { unread: m.read ? 0 : 1, urgent: !m.read && urgent ? 1 : 0, time: m.time }
}

export function applyCount(t: Topic, c: CountChange): Topic {
  if (c.unread === 0 && c.urgent === 0 && (c.time === undefined || c.time <= t.last_message_time)) return t
  const out = { ...t }
  if (t.subscribed) {
    out.unread = Math.max(0, t.unread + c.unread)
    out.unread_urgent = Math.max(0, t.unread_urgent + c.urgent)
  }
  if (c.time !== undefined && c.time > t.last_message_time) out.last_message_time = c.time
  return out
}

export function applyCountToTopics(topics: Topic[] | undefined, name: string, c: CountChange): Topic[] | undefined {
  if (!topics) return topics
  const key = name.toLowerCase()
  let changed = false
  const out = topics.map((t) => {
    if (t.name.toLowerCase() !== key) return t
    const n = applyCount(t, c)
    if (n !== t) changed = true
    return n
  })
  return changed ? out : topics
}

/**
 * Inbox totals for the sidebar and the inbox: unread and urgent over
 * subscribed topics, how many are subscribed, and how many of those hold
 * the unread ("8 unread across 5 topics", not across all 8 subscribed).
 */
export function inboxTotals(topics: Topic[] | undefined): { unread: number; urgent: number; subscribed: number; withUnread: number } {
  let unread = 0
  let urgent = 0
  let subscribed = 0
  let withUnread = 0
  for (const t of topics ?? []) {
    if (!t.subscribed || !t.can_read) continue
    subscribed++
    if (t.unread > 0) withUnread++
    unread += t.unread
    urgent += t.unread_urgent
  }
  return { unread, urgent, subscribed, withUnread }
}
