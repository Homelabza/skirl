// SPDX-License-Identifier: AGPL-3.0-only

import { useEffect, useId, useState } from 'react'
import { useGroup, useMarkGroupRead } from '../api/groupQueries.ts'
import { useMarkRead } from '../api/queries.ts'
import type { Group, Message } from '../api/types.ts'
import { safeUrl } from '../lib/links.ts'
import { seenAt } from '../lib/time.ts'
import { ErrorText } from './ErrorText.tsx'
import { MessageDetails } from './MessageDetails.tsx'

// A repeats group's other messages (RC7; docs/specs/RC7.md, section 1, "In
// the app": nothing is hidden). Under an opened group row: every message
// of the group but the row's own, newest first, a page at a time; each
// opens as a message does, with its own file, buttons, delivery lines and
// More (its link, Delete).

/** "The other 374 in this group", "The other one in its group". */
function othersText(g: Group, its: boolean): string {
  const n = g.count - 1
  return `The other ${n === 1 ? 'one' : n} in ${its ? 'its' : 'this'} group`
}

/** Under a group's row: its other messages, at once. */
export function GroupMessages({ message: m, now }: { message: Message; now: Date }) {
  if (!m.group || m.group.count < 2) return null
  return (
    <section className="group-list" aria-label={othersText(m.group, false)}>
      <h4 className="group-list-title">{othersText(m.group, false)}</h4>
      <GroupItems message={m} now={now} />
    </section>
  )
}

/**
 * Under a search result or a linked message that is one of a group: a
 * button that shows the group's other messages. Showing them opens the
 * group, which marks it read.
 */
export function GroupToggle({ message: m, now }: { message: Message; now: Date }) {
  const [open, setOpen] = useState(false)
  const id = useId()
  const markGroup = useMarkGroupRead()
  if (!m.group || m.group.count < 2) return null
  const toggle = () => {
    if (!open) markGroup.mutate({ message: m, read: true })
    setOpen(!open)
  }
  return (
    <div className="group-list">
      <button type="button" className="btn btn-ghost btn-small" aria-expanded={open} aria-controls={id} onClick={toggle}>
        {othersText(m.group, true)}
      </button>
      {open && (
        <div id={id}>
          <GroupItems message={m} now={now} />
        </div>
      )}
    </div>
  )
}

function GroupItems({ message: m, now }: { message: Message; now: Date }) {
  const q = useGroup(m)
  const [open, setOpen] = useState<string | null>(null)
  const items = (q.data?.pages.flatMap((p) => p.messages) ?? []).filter((x) => x.id !== m.id)
  const day = m.group?.last ?? m.time
  if (q.isPending) return <p className="muted small">Loading…</p>
  if (q.data === undefined) {
    return (
      <p className="form-error">
        <ErrorText error={q.error} />
      </p>
    )
  }
  return (
    <>
      {items.length === 0 ? (
        <p className="muted small">The others have expired or were deleted.</p>
      ) : (
        <ol className="group-items">
          {items.map((x) => (
            <GroupItem key={x.id} message={x} open={open === x.id} onToggle={() => setOpen(open === x.id ? null : x.id)} day={day} now={now} />
          ))}
        </ol>
      )}
      {q.hasNextPage && (
        <button type="button" className="btn btn-outline btn-small group-more" disabled={q.isFetchingNextPage} onClick={() => void q.fetchNextPage()}>
          {q.isFetchingNextPage ? 'Loading…' : 'Load more of this group'}
        </button>
      )}
    </>
  )
}

type ItemProps = { message: Message; open: boolean; onToggle: () => void; day: number; now: Date }

/** One message of the group: its time to the second, its text; opened, the rest of it. */
export function GroupItem({ message: x, open, onToggle, day, now }: ItemProps) {
  const id = useId()
  const markRead = useMarkRead()
  const t = seenAt(x.time, day, now, true)
  const { mutate } = markRead
  useEffect(() => {
    if (open && !x.read) mutate({ message: x, read: true })
    // eslint-disable-next-line react-hooks/exhaustive-deps -- on opening only
  }, [open])
  const text = x.message || x.title || ''
  return (
    <li className={`group-item ${x.read ? 'is-read' : 'is-unread'}${open ? ' is-open' : ''}`} data-message={x.id}>
      <button type="button" className="group-item-hit" aria-expanded={open} aria-controls={`${id}-d`} onClick={onToggle}>
        <time className="group-item-time" dateTime={t.iso} title={t.full}>
          {t.label}
        </time>
        <span className="group-item-text">{text}</span>
        {!x.read && <span className="group-item-status">Unread</span>}
      </button>
      {open && (
        <div id={`${id}-d`}>
          <MessageDetails message={x} click={safeUrl(x.click)} full={t.full} onOpen={() => !x.read && markRead.mutate({ message: x, read: true })} now={now} iconShown />
        </div>
      )}
    </li>
  )
}
