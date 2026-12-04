// SPDX-License-Identifier: AGPL-3.0-only

// What the delivery lines say of repeats (docs/specs/RC7.md; Help:
// docs/help/delivery.md#repeats). A repeat on a device already alerted
// for its group is either grouped (not pushed: the notification already on
// the device carries its count) or pushed quietly as an update of that
// notification. Neither is a problem, so neither shows a warning: what the
// device confirmed is on the line of the message that alerted it, and on
// each update it showed.

import type { Delivery, LogRow, RecentDelivery } from '../api/types.ts'
import { formatTime } from '../lib/time.ts'
import { deliverySentence } from '../setup/sentences.ts'

type Icon = 'ok' | 'warning' | 'failed'

/** A repeat's line under a message, or null for any other delivery (and a failed one, which reads as any failure). */
export function groupedLine(d: Pick<Delivery, 'status' | 'grouped' | 'received_at'>, now: Date): { text: string; icon: Icon } | null {
  if (!d.grouped) return null
  switch (d.status) {
    case 'skipped':
      return { text: 'grouped with the notification already on this device, not alerted separately', icon: 'ok' }
    case 'queued':
      return { text: 'sending quietly, as an update of the notification already there', icon: 'ok' }
    case 'sent':
      return { text: 'sent quietly as an update of the notification already there, not confirmed yet', icon: 'ok' }
    case 'received':
      return { text: `updated the notification already there quietly, received ${d.received_at ? formatTime(d.received_at, now).label : ''}`.trim(), icon: 'ok' }
  }
  return null
}

/** The delivery log's status of a repeat: its label, icon and the line under it; null for any other delivery. */
export function groupedLog(r: Pick<LogRow, 'status' | 'grouped'>): { label: string; icon: Icon; note: string } | null {
  if (!r.grouped) return null
  switch (r.status) {
    case 'skipped':
      return { label: 'Grouped', icon: 'ok', note: 'Not alerted separately: added to the notification already on this device.' }
    case 'queued':
      return { label: 'Queued', icon: 'ok', note: 'A quiet update of the notification already on this device.' }
    case 'sent':
      return { label: 'Sent', icon: 'ok', note: 'A quiet update of the notification already on this device.' }
    case 'received':
      return { label: 'Received', icon: 'ok', note: 'A quiet update of the notification already on this device.' }
  }
  return null
}

/** That the person closed this notification on the device, when it said so; "" otherwise. */
export function closedNote(d: Pick<Delivery, 'closed_at'>, now: Date): string {
  if (!d.closed_at) return ''
  return `Closed on the device ${formatTime(d.closed_at, now).label}: its repeats are not brought back there until they stop.`
}

/** Help's place for a line: a repeat's goes to Repeats, whatever its status. */
export function lineReason(d: Pick<Delivery, 'grouped' | 'reason'>): string | undefined {
  return d.grouped ? 'grouped' : d.reason
}

const many = (n: number, one: string, more: string) => `${n} ${n === 1 ? one : more}`

/** What a group's deliveries came to, in the words of the delivery lines, in this order. */
const SAID: [status: string, word: string][] = [
  ['received', 'received'],
  ['sent', 'waiting'],
  ['queued', 'queued'],
  ['failed', 'failed'],
  ['skipped', 'skipped'],
  ['stopped', 'stopped'],
]

/**
 * Recent deliveries' sentence for a repeats group: how many notifications
 * it took, by what became of them (as the Deliveries card counts them),
 * then what each device got: "Repeated ×375: 36 notifications to 4
 * devices, 35 received, 1 waiting. Reached 3 of 4 devices. sam's iPhone
 * waiting. 1120 repeats were added to the notification already on a device
 * instead of alerting again; 32 quiet updates carried the count." Any
 * other item, and a group of one: as before.
 */
export function recentSentence(d: RecentDelivery): string {
  if (!d.group || d.group.count < 2) return deliverySentence(d)
  const del = d.deliveries ?? {}
  const n = (s: string) => del[s] ?? 0
  const went = n('queued') + n('sent') + n('received') + n('failed')
  const what = SAID.filter(([s]) => n(s) > 0).map(([s, word]) => `, ${n(s)} ${word}`)
  const parts = [`Repeated ×${d.group.count}: ${many(went, 'notification', 'notifications')} to ${many(d.total, 'device', 'devices')}${what.join('')}.`, deliverySentence(d)]
  const tail: string[] = []
  if (d.grouped) tail.push(`${many(d.grouped, 'repeat was', 'repeats were')} added to the notification already on a device instead of alerting again`)
  if (d.updates) tail.push(`${many(d.updates, 'quiet update', 'quiet updates')} carried the count`)
  if (tail.length > 0) parts.push(`${tail.join('; ')}.`)
  return parts.join(' ')
}
