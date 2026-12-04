// SPDX-License-Identifier: AGPL-3.0-only

import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { MemoryRouter } from 'react-router'
import { describe, expect, it } from 'vitest'
import { LogLine } from '../admin/DeliveryLog.tsx'
import { pushKeys } from '../api/push.ts'
import type { Delivery, LogRow, RecentDelivery } from '../api/types.ts'
import { DeliveryLines } from './DeliveryLines.tsx'
import { closedNote, groupedLine, groupedLog, recentSentence } from './deliveryGroups.ts'

// RC7: what a repeat's delivery lines say, under a message, in the
// delivery log and in Diagnostics' Recent deliveries. On rc.6 a grouped
// repeat read "skipped: grouped" with a warning, an update as any push,
// and Recent deliveries listed each repeat.

const NOW = new Date(1_795_600_000 * 1000)
const T = 1_795_600_000 - 120

function html(node: ReactNode, seed?: (qc: QueryClient) => void): string {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } })
  seed?.(qc)
  return renderToStaticMarkup(
    <QueryClientProvider client={qc}>
      <MemoryRouter>{node}</MemoryRouter>
    </QueryClientProvider>,
  )
}
const text = (h: string) => h.replace(/<[^>]+>/g, '').replace(/&#x27;/g, "'").replace(/&quot;/g, '"').replace(/&amp;/g, '&')

const base: Delivery = { id: 1, device_id: 7, device_label: 'Pixel 8', status: 'skipped', attempts: 0, created_at: T }

describe("a repeat's lines", () => {
  it('say it was grouped, or sent as a quiet update, never with a warning, and send Help to Repeats', () => {
    const lines: Delivery[] = [
      { ...base, id: 1, status: 'received', received_at: T, created_at: T },
      { ...base, id: 2, status: 'skipped', reason: 'grouped', grouped: true },
      { ...base, id: 3, status: 'sent', grouped: true, sent_at: T },
      { ...base, id: 4, status: 'received', grouped: true, received_at: T, closed_at: T + 60 },
    ]
    const h = html(<DeliveryLines messageId="m1" now={NOW} />, (qc) => qc.setQueryData(pushKeys.deliveries('m1'), lines))
    const t = text(h)
    expect(t).toContain('grouped with the notification already on this device, not alerted separately')
    expect(t).toContain('sent quietly as an update of the notification already there, not confirmed yet')
    expect(t).toContain('updated the notification already there quietly, received')
    expect(t).toContain('Closed on the device')
    expect(t).not.toContain('skipped: grouped')
    expect(h).not.toContain('status-warning')
    expect(h.match(/href="\/help\/delivery#repeats"/g)?.length).toBe(3)
  })

  it('a failed update reads as any failure', () => {
    expect(groupedLine({ status: 'failed', grouped: true }, NOW)).toBeNull()
    expect(groupedLine({ status: 'sent' }, NOW)).toBeNull()
  })

  it('in the delivery log: Grouped, or the status with "a quiet update", and when it was closed', () => {
    const row: LogRow = {
      id: 9, message_id: 'm1', message_title: 'Integrity checksum changed.', message_text: 'file 2', topic: 'wazuh', user: 'ann',
      device_id: 7, device: 'Pixel 8', status: 'skipped', reason: 'grouped', attempts: 0, created_at: T, sent_at: 0, received_at: 0, grouped: true,
    }
    const t = text(html(<table><tbody><LogLine r={row} now={NOW} onDevice={() => undefined} /></tbody></table>))
    expect(t).toContain('Grouped')
    expect(t).toContain('Not alerted separately: added to the notification already on this device.')
    expect(t).not.toContain('Not sent')
    const sent = text(html(<table><tbody><LogLine r={{ ...row, status: 'sent', reason: '', closed_at: T }} now={NOW} onDevice={() => undefined} /></tbody></table>))
    expect(sent).toContain('A quiet update of the notification already on this device.')
    expect(sent).toContain('Closed on the device')
    expect(groupedLog({ status: 'failed', grouped: true })).toBeNull()
    expect(closedNote({}, NOW)).toBe('')
  })
})

describe('Recent deliveries', () => {
  const group: RecentDelivery = {
    id: 'm375', topic: 'wazuh', time: T, total: 4, counts: { received: 3, sent: 1 },
    not_received: [{ user: 'sam', device: 'Safari', platform: 'iOS', status: 'sent', reason: '' }],
    group: { seq: 11, count: 375, first: T - 120, last: T }, deliveries: { received: 19, sent: 1, stopped: 1 }, grouped: 1480, updates: 16,
  }
  it('sum up a group once: the notifications it took, as the Deliveries card counts them, then by device', () => {
    expect(recentSentence(group)).toBe(
      "Repeated ×375: 20 notifications to 4 devices, 19 received, 1 waiting, 1 stopped. Reached 3 of 4 devices. sam's iPhone waiting. 1480 repeats were added to the notification already on a device instead of alerting again; 16 quiet updates carried the count.",
    )
  })
  it('any other message, and a group of one, as before', () => {
    const { group: _g, grouped: _r, updates: _u, deliveries: _d, ...plain } = group
    expect(recentSentence(plain)).toBe("Reached 3 of 4 devices. sam's iPhone waiting.")
    expect(recentSentence({ ...plain, group: { seq: 12, count: 1, first: T, last: T } })).toBe("Reached 3 of 4 devices. sam's iPhone waiting.")
  })
})
