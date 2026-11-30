// SPDX-License-Identifier: AGPL-3.0-only

import { MUTED_FOREVER } from '../api/types.ts'

/** "Muted until 14:00", "Muted until Fri 09:00", or until switched back on. */
export function mutedText(until: number, now: Date): string {
  if (until === MUTED_FOREVER) return 'Muted until you turn it back on'
  const d = new Date(until * 1000)
  const sameDay = d.toDateString() === now.toDateString()
  const fmt = new Intl.DateTimeFormat(undefined, sameDay ? { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' } : { weekday: 'short', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' })
  return `Muted until ${fmt.format(d)}`
}
