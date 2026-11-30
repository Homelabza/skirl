// SPDX-License-Identifier: AGPL-3.0-only

import { api } from '../api/client.ts'

/** As many ids as POST /api/v1/messages/existing takes at once. */
const MAX_IDS = 100

/** What the app needs of a notification showing. */
export type Shown = {
  /** The message id, or "" (a test notification, an action's failure). */
  id: string
  /** It already stands in for a deleted or cleared message (one line, nothing of it). */
  placeholder: boolean
}

/**
 * A notification's data as the worker shows it ({id, withdrawn, ...}) or as
 * a browser made it from a declarative push ({skirl: {id}}). The worker
 * must stay one file, so this repeats sw/withdraw.ts's noteOf.
 */
export function shownOf(data: unknown): Shown {
  const d = (typeof data === 'object' && data !== null ? data : {}) as { id?: unknown; withdrawn?: unknown; skirl?: { id?: unknown } }
  const id = typeof d.id === 'string' ? d.id : typeof d.skirl?.id === 'string' ? d.skirl.id : ''
  return { id, placeholder: d.withdrawn === true }
}

/**
 * Which to close (indexes into shown): the placeholders, and those of
 * messages no longer there (present: the ids the server still has for
 * this person, and any not asked about). Never one without a message id.
 */
export function staleNotes(shown: Shown[], present: ReadonlySet<string>): number[] {
  const out: number[] = []
  shown.forEach((n, i) => {
    if (n.placeholder || (n.id && !present.has(n.id))) out.push(i)
  })
  return out
}

/**
 * Closes this device's notifications of messages that are no longer there
 * (deleted, perhaps while this device was off), and the lines that stood
 * in for them: what a browser that gets no withdrawal (Safari, an iPhone)
 * still shows (docs/specs/T4.md, item 2). One request, none when no
 * notification of a message is showing.
 */
export async function closeStaleNotifications(): Promise<void> {
  if (!('serviceWorker' in navigator)) return
  const reg = await navigator.serviceWorker.getRegistration('/')
  if (!reg || typeof reg.getNotifications !== 'function') return
  const notifications = await reg.getNotifications()
  const shown = notifications.map((n) => shownOf(n.data))
  const ids = [...new Set(shown.filter((n) => n.id && !n.placeholder).map((n) => n.id))]
  const present = new Set(ids.slice(MAX_IDS)) // not asked about: kept
  const asked = ids.slice(0, MAX_IDS)
  if (asked.length > 0) {
    const res = await api<{ ids: string[] }>('/messages/existing', { method: 'POST', body: { ids: asked }, allow401: true })
    for (const id of res.ids) present.add(id)
  }
  for (const i of staleNotes(shown, present)) notifications[i]?.close()
}
