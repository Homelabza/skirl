// SPDX-License-Identifier: AGPL-3.0-only

import { type ReactNode, useEffect, useMemo, useRef, useState } from 'react'
import type { MessageFilter } from '../api/cache.ts'
import { ApiError } from '../api/client.ts'
import { rowKey } from '../api/groups.ts'
import { useMessages } from '../api/queries.ts'
import type { Message } from '../api/types.ts'
import { dayGroup } from '../lib/time.ts'
import { useNow } from '../lib/useNow.ts'
import { ErrorText } from './ErrorText.tsx'
import { LearnMore } from './LearnMore.tsx'
import { MessageRow } from './MessageRow.tsx'
import { QueryError } from './QueryError.tsx'

type Props = {
  filter: MessageFilter
  showTopic?: boolean
  words?: string[]
  /** Shown when the list is empty. */
  empty: ReactNode
  /** A row to open on arrival (from a /m/{id} link): a message's id, or its row's key (api/groups.ts rowKey). */
  initiallyExpanded?: string
  /** Not fetched until true (search waits for a query). */
  enabled?: boolean
  /** Rendered before the first day (a linked message from further back); expanded and toggle take row keys. */
  before?: (expanded: string | null, toggle: (key: string) => void, now: Date) => ReactNode
}

type Day = { key: string; label: string; messages: Message[] }

function groupByDay(ms: Message[], now: Date): Day[] {
  const out: Day[] = []
  for (const m of ms) {
    const g = dayGroup(m.time, now)
    const last = out[out.length - 1]
    if (last && last.key === g.key) last.messages.push(m)
    else out.push({ ...g, messages: [m] })
  }
  return out
}

/**
 * Messages grouped by day, newest first. More load as the end scrolls into
 * view; the Load more button is the keyboard path.
 */
export function MessageList({ filter, showTopic = true, words, empty, initiallyExpanded, enabled = true, before }: Props) {
  const q = useMessages(filter, enabled)
  // Search shows every message as its own row; the other lists a repeats
  // group as one (RC7).
  const oneMessage = !!filter.q
  const [expanded, setExpanded] = useState<string | null>(initiallyExpanded ?? null)
  const toggle = (key: string) => setExpanded((e) => (e === key ? null : key))
  const messages = useMemo(() => q.data?.pages.flatMap((p) => p.messages) ?? [], [q.data])
  // A link opens a message by its id; once its row is here, the row stays
  // open by its key, so a repeat that becomes the group's row keeps it open.
  const linkedRow = expanded === null ? undefined : messages.find((m) => m.id === expanded)
  const linkedKey = linkedRow ? rowKey(linkedRow, oneMessage) : null
  // Adjusting state while rendering, as React's docs show (lib/useSynced.ts).
  if (linkedKey !== null && linkedKey !== expanded) setExpanded(linkedKey)
  // A search the server cut short at its bounds (the newest 10,000 matches,
  // 2 seconds) says so: older matches may be missing.
  const cutShort = q.data?.pages[q.data.pages.length - 1]?.cut_short === true
  const now = useNow()
  const groups = groupByDay(messages, now)

  const sentinel = useRef<HTMLDivElement>(null)
  const { hasNextPage, isFetchingNextPage, fetchNextPage } = q
  useEffect(() => {
    const el = sentinel.current
    if (!el || !hasNextPage) return
    const io = new IntersectionObserver((entries) => {
      if (entries.some((e) => e.isIntersecting) && !isFetchingNextPage) void fetchNextPage()
    }, { rootMargin: '400px' })
    io.observe(el)
    return () => io.disconnect()
  }, [hasNextPage, isFetchingNextPage, fetchNextPage])

  if (!enabled) return <>{before?.(expanded, toggle, now)}{empty}</>
  if (q.isPending) {
    return (
      <p className="list-status" role="status">
        Loading messages…
      </p>
    )
  }
  // A refresh that failed keeps the list (QueryError says it is not up to
  // date below); only a first load that failed has nothing to show.
  if (q.isError && q.data === undefined) {
    // A search the server refused says why; trying again would not help.
    if (q.error instanceof ApiError && q.error.code === 40098) {
      return (
        <p className="list-status" role="alert">
          <ErrorText error={q.error} />
        </p>
      )
    }
    // Searches wait their turn (one per person, two on the server at once).
    if (q.error instanceof ApiError && q.error.code === 42991) {
      return (
        <p className="list-status" role="alert">
          The server is busy with other searches. <button type="button" className="btn btn-ghost btn-small" onClick={() => void q.refetch()}>Search again</button>
        </p>
      )
    }
    // What happened, in words (lib/errors.ts): the server did not answer, or why it refused.
    return (
      <p className="list-status" role="alert">
        Messages could not be loaded. <ErrorText error={q.error} />{' '}
        <button type="button" className="btn btn-ghost btn-small" onClick={() => void q.refetch()}>
          Try again
        </button>
      </p>
    )
  }
  return (
    <div className="message-list">
      <QueryError query={q} />
      {before?.(expanded, toggle, now)}
      {messages.length === 0 && empty}
      {groups.map((g) => (
        <section key={g.key} className="day" aria-labelledby={`day-${g.key}`}>
          <h2 className="day-heading" id={`day-${g.key}`}>
            {g.label}
          </h2>
          {g.messages.map((m) => {
            const key = rowKey(m, oneMessage)
            return (
              <MessageRow
                key={key}
                message={m}
                expanded={expanded === key || expanded === m.id}
                onToggle={() => toggle(key)}
                showTopic={showTopic}
                words={words}
                now={now}
                oneMessage={oneMessage}
              />
            )
          })}
        </section>
      ))}
      {cutShort && (
        <p className="list-status" role="status">
          {hasNextPage
            ? 'Search cut short: these are the newest matches it had time for. Load more looks further back.'
            : 'Search cut short: it could not look at every match. Add a word, or search in one topic, to narrow it.'}{' '}
          <LearnMore page="inbox" heading="when-a-search-is-cut-short" />
        </p>
      )}
      {hasNextPage && (
        <div className="load-more" ref={sentinel}>
          <button type="button" className="btn btn-outline" disabled={isFetchingNextPage} onClick={() => void fetchNextPage()}>
            {isFetchingNextPage ? 'Loading…' : 'Load more'}
          </button>
        </div>
      )}
    </div>
  )
}
