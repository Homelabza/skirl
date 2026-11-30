// SPDX-License-Identifier: AGPL-3.0-only

// Every sender Skirl has steps for, for "Connect a system" (docs/specs/T1a.md,
// section 5): the entries of SNIPPETS and WEBHOOKS, which stay the single
// source of the steps, grouped.

import type { Topic, TopicSender } from '../api/types.ts'
import { type SenderGroup, type SenderTile, SNIPPETS, type SnippetId } from './snippets.ts'
import { WEBHOOKS, type WebhookId } from './webhookSnippets.ts'

export type SenderId = SnippetId | WebhookId

export type Sender = SenderTile & { id: SenderId; label: string }

/** The groups in the order the page shows them. */
export const GROUPS: { id: SenderGroup; label: string }[] = [
  { id: 'scripts', label: 'Scripts and commands' },
  { id: 'monitoring', label: 'Monitoring' },
  { id: 'code', label: 'Code hosting' },
  { id: 'chat', label: 'Chat-style webhooks' },
  { id: 'other', label: 'Something else' },
]

export const SENDERS: Sender[] = [...SNIPPETS, ...WEBHOOKS].map(({ id, label, group, gets, suggest }) => ({ id, label, group, gets, suggest }))

export function isSender(id: string | null | undefined): id is SenderId {
  return SENDERS.some((s) => s.id === id)
}

// Which topics a sender sends to (SEC3, A3): the server records each
// template that posts to a topic (topic.senders), so a sender is known by
// its template. The senders that speak plain ntfy (curl, Shell, Python,
// Apprise, Uptime Kuma, Home Assistant) name none, so they are never known.

/** The sender that posts with a template: its own entry, or Any webhook for generic and for a template of this server's own. */
export function senderOfTemplate(name: string): SenderId {
  const n = name.toLowerCase()
  return WEBHOOKS.find((h) => h.template === n && h.id !== 'webhook')?.id ?? 'webhook'
}

/** Whether Skirl can tell which topics a sender sends to: it posts with a template. */
export function knowable(id: SenderId): boolean {
  return WEBHOOKS.some((h) => h.id === id)
}

/** A topic's senders, one record each (the most recent of its templates), the most recent first. */
export function sendersOf(topic: Topic): { id: SenderId; seen: TopicSender }[] {
  const out: { id: SenderId; seen: TopicSender }[] = []
  for (const s of [...(topic.senders ?? [])].sort((a, b) => b.last_at - a.last_at)) {
    const id = senderOfTemplate(s.template)
    if (!out.some((o) => o.id === id)) out.push({ id, seen: s })
  }
  return out
}

/** The topics a sender sends to that this person may send to, the most recent first. */
export function topicsUsing(topics: Topic[] | undefined, id: SenderId): { topic: Topic; seen: TopicSender }[] {
  const out: { topic: Topic; seen: TopicSender }[] = []
  for (const t of topics ?? []) {
    const s = t.can_publish ? sendersOf(t).find((x) => x.id === id) : undefined
    if (s) out.push({ topic: t, seen: s.seen })
  }
  return out.sort((a, b) => b.seen.last_at - a.seen.last_at)
}

/** A topic's Send tab, at a sender: where "Open your setup" goes. */
export function setupHref(topic: string, id: SenderId): string {
  return `/topics/${encodeURIComponent(topic)}?tab=send&sender=${encodeURIComponent(id)}`
}

/** The senders matching a search: every word in its name, line or group. */
export function searchSenders(query: string): Sender[] {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean)
  if (words.length === 0) return SENDERS
  return SENDERS.filter((s) => {
    const text = `${s.label} ${s.gets} ${GROUPS.find((g) => g.id === s.group)?.label ?? ''} ${s.id}`.toLowerCase()
    return words.every((w) => text.includes(w))
  })
}
