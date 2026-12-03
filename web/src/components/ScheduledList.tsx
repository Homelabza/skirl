// SPDX-License-Identifier: AGPL-3.0-only

import { useCancelScheduled, useScheduled } from '../api/scheduled.ts'
import type { Message } from '../api/types.ts'
import { formatTime } from '../lib/time.ts'
import { useNow } from '../lib/useNow.ts'
import { ErrorText } from './ErrorText.tsx'
import { QueryError } from './QueryError.tsx'

/**
 * A topic's messages waiting for their time (docs/specs/M6b.md, section
 * 2), soonest first, each with when it goes out and Cancel where the
 * person may cancel it (its sender, the topic's managers, admins). Someone
 * who may only send sees only what they scheduled.
 */
export function ScheduledList({ topic }: { topic: string }) {
  const list = useScheduled(topic, true)
  const now = useNow(30_000)
  if (list.isPending) return <p className="list-status">Loading…</p>
  if (list.data === undefined) return <p className="form-error"><ErrorText error={list.error} /></p>
  if (list.data.messages.length === 0) return <p className="empty">Nothing scheduled here.</p>
  return (
    <>
      <QueryError query={list} />
      <ul className="scheduled-list" aria-label="Scheduled messages">
        {list.data.messages.map((m) => (
          <ScheduledItem key={m.id} m={m} topic={topic} now={now} />
        ))}
      </ul>
    </>
  )
}

function ScheduledItem({ m, topic, now }: { m: Message; topic: string; now: Date }) {
  const cancel = useCancelScheduled(topic)
  const due = formatTime(m.time, now)
  const heading = m.title || m.message || ''
  return (
    <li className="scheduled-item">
      <div className="scheduled-main">
        <span className="scheduled-due">
          Sends{' '}
          <time dateTime={due.iso} title={due.full}>
            {new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short', hourCycle: 'h23' }).format(new Date(m.time * 1000))}
          </time>
        </span>
        <span className="scheduled-heading">{heading}</span>
        {m.title && m.message && <span className="muted small">{m.message}</span>}
        {cancel.isError && <span className="form-error small"><ErrorText error={cancel.error} /></span>}
      </div>
      {m.can_delete && (
        <button type="button" className="btn btn-outline btn-small" disabled={cancel.isPending} onClick={() => cancel.mutate(m.id)} aria-label={`Cancel ${heading}`}>
          Cancel
        </button>
      )}
    </li>
  )
}
