// SPDX-License-Identifier: AGPL-3.0-only

import { useDeliveries } from '../api/push.ts'
import type { Delivery } from '../api/types.ts'
import { statusHelp } from '../help/entries.ts'
import { formatTime } from '../lib/time.ts'
import { handlerText } from '../push/handler.ts'
import { closedNote, groupedLine, lineReason } from './deliveryGroups.ts'
import { HelpEntry } from './HelpEntry.tsx'
import { LearnMore } from './LearnMore.tsx'
import { StatusIcon } from './StatusIcon.tsx'

function line(d: Delivery, now: Date): { text: string; icon: 'ok' | 'warning' | 'failed' } {
  switch (d.status) {
    case 'received':
      return { text: `received ${d.received_at ? formatTime(d.received_at, now).label : ''}`.trim(), icon: d.handler ? 'warning' : 'ok' }
    case 'sent':
      return { text: 'sent, not confirmed yet', icon: 'warning' }
    case 'queued':
      return { text: d.attempts > 0 ? `retrying (attempt ${d.attempts + 1})` : 'sending', icon: 'warning' }
    case 'skipped':
      return { text: `skipped: ${d.reason ?? ''}`, icon: 'warning' }
    case 'failed':
      return { text: `failed: ${d.reason ?? ''}`, icon: 'failed' }
  }
}

/** The service worker's report of a step that failed, in plain words, with where Help explains it. */
export function HandlerLine({ d, className = 'delivery-handler' }: { d: { handler?: Delivery['handler'] }; className?: string }) {
  if (!d.handler) return null
  return (
    <span className={className}>
      {handlerText(d.handler)}{' '}
      <LearnMore page="delivery" heading="shown-but-skirls-code-on-the-device-failed" />
    </span>
  )
}

/**
 * What the push service said when it refused a push, as plain text in
 * quotes, so its words are never taken for Skirl's (T6).
 */
export function AnswerLine({ d, className = 'delivery-answer' }: { d: { answer?: string }; className?: string }) {
  if (!d.answer) return null
  return <span className={className}>The push service said: “{d.answer}”</span>
}

/** One line per own device from the delivery log of an open message. */
export function DeliveryLines({ messageId, now }: { messageId: string; now: Date }) {
  const q = useDeliveries(messageId, true)
  if (!q.data || q.data.length === 0) return null
  return (
    <ul className="delivery-lines" aria-label="Delivery to your devices">
      {q.data.map((d) => {
        // A repeat on a device already alerted says so (deliveryGroups.ts).
        const l = groupedLine(d, now) ?? line(d, now)
        const help = statusHelp(d.status, lineReason(d))
        const closed = closedNote(d, now)
        return (
          <li key={d.id} className={`delivery-line status-${d.status}`}>
            <StatusIcon kind={l.icon} />
            <span className="delivery-device">{d.device_label || d.device_platform || 'Device'}</span>
            <span>{l.text}</span> <HelpEntry to={help} />
            <AnswerLine d={d} />
            <HandlerLine d={d} />
            {/* laid out as the answer under it (styles/check-device.css) */}
            {closed && <span className="delivery-answer delivery-closed">{closed}</span>}
          </li>
        )
      })}
    </ul>
  )
}
