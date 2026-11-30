// SPDX-License-Identifier: AGPL-3.0-only

import type { RecentDelivery } from '../api/types.ts'

/** "iPhone", "Firefox": a short name for a device in a sentence. */
export function shortDevice(label: string, platform: string): string {
  if (platform === 'iOS') return 'iPhone'
  if (platform === 'iPadOS') return 'iPad'
  const i = label.indexOf(' on ')
  return i > 0 ? label.slice(0, i) : label || 'device'
}

const WORDS: Record<string, string> = { queued: 'queued', sent: 'waiting', skipped: 'skipped', failed: 'failed' }

/** "Reached 2 of 4 devices. sam's iPhone skipped (muted), priya's Firefox waiting." */
export function deliverySentence(d: RecentDelivery): string {
  const received = d.counts.received ?? 0
  let s = `Reached ${received} of ${d.total} ${d.total === 1 ? 'device' : 'devices'}.`
  const rest = d.not_received.map((n) => {
    const why = n.reason && (n.status === 'skipped' || n.status === 'failed') ? ` (${n.reason})` : ''
    return `${n.user}'s ${shortDevice(n.device, n.platform)} ${WORDS[n.status] ?? n.status}${why}`
  })
  if (rest.length) s += ` ${rest.join(', ')}.`
  return s
}
