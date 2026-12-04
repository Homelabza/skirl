// SPDX-License-Identifier: AGPL-3.0-only

// Repeats groups in the app's caches (docs/specs/RC7.md, section 1, "In the
// app"; the server's rule is internal/store/groups.go). A message list
// shows a group as one row, its newest stored message, carrying the group
// (seq, count, first, last); search shows every message as its own row,
// each carrying its group; a group's own list (GET /messages/{id}/group)
// is every message of it, newest first. Pure updates of the cached pages,
// as in cache.ts, which the stream and the person's own actions apply.

import type { QueryClient } from '@tanstack/react-query'
import type { Pages } from './cache.ts'
import type { Group, Message } from './types.ts'

/** The group a list row stands for: two or more stored messages. A group of one is an ordinary row. */
export function repeated(m: Message): Group | undefined {
  return m.group && m.group.count >= 2 ? m.group : undefined
}

/** A message list's row of m's group, other than m itself. */
export function groupRow(data: Pages | undefined, m: Message): Message | undefined {
  const seq = m.group?.seq
  if (seq === undefined) return undefined
  for (const p of data?.pages ?? []) {
    const r = p.messages.find((x) => x.id !== m.id && x.group?.seq === seq)
    if (r) return r
  }
  return undefined
}

/** The newest message of group seq the data holds. */
export function newestOf(data: Pages | undefined, seq: number): Message | undefined {
  let out: Message | undefined
  for (const p of data?.pages ?? []) for (const x of p.messages) if (x.group?.seq === seq && (!out || x.seq > out.seq)) out = x
  return out
}

/** Whether g is the group as it is later than `than`: a group only grows live (a delete is asked for again). */
function later(g: Group, than: Group): boolean {
  return g.seq === than.seq && (g.last > than.last || (g.last === than.last && g.count > than.count))
}

/** Every message of g's group in the data carries g, where g is later than what it has (search results, a group's own list). */
export function refreshGroup(data: Pages | undefined, g: Group): Pages | undefined {
  if (!data) return data
  let changed = false
  const pages = data.pages.map((p) => {
    if (!p.messages.some((x) => x.group && later(g, x.group))) return p
    changed = true
    return { ...p, messages: p.messages.map((x) => (x.group && later(g, x.group) ? { ...x, group: g } : x)) }
  })
  return changed ? { ...data, pages } : data
}

/** A new message of the group into the group's own list: at the top, unless there, and every message carries the group as m has it. */
export function insertIntoGroup(data: Pages | undefined, m: Message): Pages | undefined {
  if (!data || data.pages.length === 0 || !m.group) return data
  const there = data.pages.some((p) => p.messages.some((x) => x.id === m.id))
  const out = refreshGroup(data, m.group) ?? data
  if (there) return out
  const [first, ...rest] = out.pages
  return { ...out, pages: [{ ...first, messages: [m, ...first.messages].sort((a, b) => b.seq - a.seq) }, ...rest] }
}

/** The key of a group's own list. */
export const groupKey = (seq: number) => ['group', seq] as const

/**
 * What an open group's row shows: the message it was opened on (pin), as
 * the group's own list has it now, with the group as the row has it; the
 * row's message when it was opened on that, or that one is gone.
 */
export function openOn(row: Message, pin: string | null, list: Pages | undefined): Message {
  if (pin === null || pin === row.id) return row
  for (const p of list?.pages ?? []) {
    const x = p.messages.find((y) => y.id === pin)
    if (x) return { ...x, group: row.group }
  }
  return row
}

/**
 * What a list row is, for what is open and for React: a group's row is its
 * group, whichever message is its newest now, so a repeat arriving does
 * not close it; a search result (oneMessage) is its message.
 */
export function rowKey(m: Message, oneMessage = false): string {
  return !oneMessage && m.group ? `g${m.group.seq}` : m.id
}

// What a tab knows of a group's newest message, for the counts: a group
// counts once, as its newest stored message (docs/specs/RC7.md, "In the
// app"). A list's row of the group is that message; a group's own list
// has it first; and the newest one seen live is kept too, for a tab that
// holds no list of the group (Admin → Overview, another topic's page), so
// that a repeat there needs nothing asked either.

const seen = new WeakMap<QueryClient, Map<number, Message>>()

function newestSeen(qc: QueryClient): Map<number, Message> {
  let m = seen.get(qc)
  if (!m) {
    m = new Map()
    seen.set(qc, m)
  }
  return m
}

/** m was seen live: the newest of its group, if it is newer than the one seen before. */
export function rememberNewest(qc: QueryClient, m: Message) {
  if (!m.group) return
  const known = newestSeen(qc)
  const before = known.get(m.group.seq)
  if (before && before.seq >= m.seq) return
  if (known.size > 2000) known.clear()
  known.set(m.group.seq, m)
}

/** A read event, applied to the newest messages seen live. */
export function readSeen(qc: QueryClient, apply: (m: Message) => Message) {
  const known = newestSeen(qc)
  for (const [k, v] of known) known.set(k, apply(v))
}

/** The message with this id among the newest seen live. */
export function seenMessage(qc: QueryClient, id: string): Message | undefined {
  for (const v of newestSeen(qc).values()) if (v.id === id) return v
  return undefined
}

/**
 * The newest message of group seq this tab knows, other than `except`: the
 * newest of those cached, if it still says it is the newest (its group's
 * last time is its own; a search result older than the newest is not).
 * Undefined: not known here.
 */
export function knownNewest(qc: QueryClient, seq: number, except?: string): Message | undefined {
  let out = newestSeen(qc).get(seq)
  if (out?.id === except) out = undefined
  for (const [, d] of qc.getQueriesData<Pages>({ predicate: (q) => q.queryKey[0] === 'messages' || q.queryKey[0] === 'group' })) {
    for (const p of d?.pages ?? []) {
      for (const x of p.messages) if (x.id !== except && x.group?.seq === seq && (!out || x.seq > out.seq)) out = x
    }
  }
  return out && out.group && out.time >= out.group.last ? out : undefined
}

/**
 * Whether m's read state counts (RC7): a message in no group, or alone in
 * its group, always does; one of a group only as the group's newest.
 * 'unknown': the newest is not known here (the counts are asked for).
 */
export function countsAs(qc: QueryClient, m: Message): 'yes' | 'no' | 'unknown' {
  const g = m.group
  if (!g) return 'yes'
  const n = knownNewest(qc, g.seq)
  if (n) return n.id === m.id ? 'yes' : 'no'
  if (g.count < 2) return 'yes'
  return m.time < g.last ? 'no' : 'unknown'
}

/**
 * A group's own list, made without asking when m is its second message
 * and the first is known (before): a row opened as one message stays open
 * as a group of two, and must not cost a request because a repeat came.
 */
export function seedGroup(qc: QueryClient, m: Message, before: Message | undefined) {
  const g = m.group
  if (!g || g.count !== 2 || !before || before.seq >= m.seq) return
  if (qc.getQueryData(groupKey(g.seq)) !== undefined) return
  qc.setQueryData<Pages>(groupKey(g.seq), { pages: [{ messages: [m, { ...before, group: g }], next: '' }], pageParams: [''] })
}
