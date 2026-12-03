// SPDX-License-Identifier: AGPL-3.0-only

import { GROUP_QUIET, type Grouping, type GroupingDay, type Token, type Visibility } from '../api/types.ts'
import { effectivePriority, PRIORITIES, priorityText } from '../lib/priority.ts'

export type TabId = 'messages' | 'send' | 'access' | 'settings'

export const TAB_LABELS: Record<TabId, string> = {
  messages: 'Messages',
  send: 'Send to this topic',
  access: 'Access',
  settings: 'Settings',
}

export const tabId = (base: string, t: TabId) => `${base}-tab-${t}`
export const panelId = (base: string, t: TabId) => `${base}-panel-${t}`

/** What each visibility means, in one sentence. */
export const VISIBILITY_MEANS: Record<Visibility, string> = {
  private: 'Only the people listed here, and admins, can read or send.',
  public_read: 'Anyone can read without signing in; only the people listed here can send.',
  public_write: 'Anyone can send without signing in; only the people listed here can read. What is sent without signing in, anyone who can send can delete.',
  public: 'Anyone can read and send without signing in. What is sent without signing in, anyone who can send can delete.',
}

/** The token "New token" makes: publish to this topic only. */
export const publishTokenName = (topic: string) => `${topic}-publish`

/** An active token made by "New token" for this topic. */
export function isPublishToken(t: Token, topic: string, now: number): boolean {
  return (
    t.name === publishTokenName(topic) &&
    t.topic?.toLowerCase() === topic.toLowerCase() &&
    t.can_publish &&
    !t.can_read &&
    !t.revoked_at &&
    (!t.expires_at || t.expires_at > now)
  )
}

/** A test message from the Send tab has no priority, so it counts as 3 Default. */
export const TEST_PRIORITY = effectivePriority(undefined)

/**
 * What the Send tab says beside Send a test message (RC1, item 2): how many
 * devices are subscribed and, when some of them are not notified at every
 * priority now (a mute, a person's minimum priority or quiet hours, a
 * failing device), from which priority how many are, and so how many the
 * test reaches. A device notified at one priority is at every higher one.
 */
export function reachText(devices: number | undefined, notified: readonly number[] | undefined): string {
  if (devices === undefined) return ''
  if (devices === 0) return 'No device is subscribed to it yet.'
  const subscribed = `${devices} ${devices === 1 ? 'device' : 'devices'} subscribed`
  const at = (p: number) => notified?.[p - 1] ?? devices
  if (PRIORITIES.every((p) => at(p) === devices)) return `Goes to ${devices} subscribed ${devices === 1 ? 'device' : 'devices'}.`
  const steps = PRIORITIES.filter((p) => at(p) > (p === 1 ? 0 : at(p - 1))).map((p) => `${at(p)} from ${priorityText(p)}`)
  if (steps.length === 0) return `${subscribed}, and none is notified now at any priority, so a test reaches none.`
  const test = at(TEST_PRIORITY)
  return `${subscribed}. Notified now: ${steps.join(', ')}, so a test (${priorityText(TEST_PRIORITY)}) reaches ${test === 0 ? 'none' : test}.`
}

// Grouping repeats (RC7): the fields of topic/GroupingFields.tsx.

/** The grouping fields as typed: the quiet time is text until it is saved. */
export type GroupingValues = { repeats: boolean; quiet: string }

export const groupingValues = (g: Grouping): GroupingValues => ({ repeats: g.repeats, quiet: String(g.quiet_minutes) })

/** Whether the quiet time typed is one the server takes: whole minutes, 5 to 60. */
export function quietOk(quiet: string): boolean {
  const n = Number(quiet)
  return quiet.trim() !== '' && Number.isInteger(n) && n >= GROUP_QUIET.min && n <= GROUP_QUIET.max
}

/** What the fields would save; the quiet time as it was when it cannot be read (Save is off then). */
export const groupingOf = (v: GroupingValues, saved: Grouping): Grouping => ({ repeats: v.repeats, quiet_minutes: quietOk(v.quiet) ? Number(v.quiet) : saved.quiet_minutes })

/**
 * What grouping did in the last 24 hours, at a glance (Admin → Overview,
 * a topic's page): "374 repeats grouped in the last 24 hours, 1496 fewer alerts".
 */
export function groupingDayText(d: GroupingDay): string {
  return `${d.repeats} ${d.repeats === 1 ? 'repeat' : 'repeats'} grouped in the last 24 hours, ${d.saved} fewer ${d.saved === 1 ? 'alert' : 'alerts'}`
}
