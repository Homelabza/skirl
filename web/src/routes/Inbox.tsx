// SPDX-License-Identifier: AGPL-3.0-only

import { Link, useOutletContext } from 'react-router'
import { inboxTotals } from '../api/cache.ts'
import { useMarkAllRead, useMessages, useTopics } from '../api/queries.ts'
import type { Topic, User } from '../api/types.ts'
import { CodeBox } from '../components/CodeBox.tsx'
import { Composer } from '../components/Composer.tsx'
import { Filters } from '../components/Filters.tsx'
import { toFilter, useFilter } from '../lib/filters.ts'
import { FIRST_MESSAGE, firstSend } from '../lib/firstTopic.ts'
import { MessageList } from '../components/MessageList.tsx'
import { NotifyBanner } from '../components/NotifyBanner.tsx'
import { SetupBanner } from '../components/SetupBanner.tsx'
import { useTitle } from '../lib/title.ts'

export function Inbox() {
  const user = useOutletContext<User>()
  const [asked, setFilter] = useFilter()
  const filter = asked === 'scheduled' ? 'all' : asked // a topic's filter only
  const topics = useTopics()
  const totals = inboxTotals(topics.data)
  const f = toFilter(filter)
  const list = useMessages(f)
  const markAll = useMarkAllRead()
  useTitle('Inbox')
  const newest = list.data?.pages[0]?.messages[0]
  const noTopics = topics.isSuccess && totals.subscribed === 0

  return (
    <>
      <header className="page-header">
        <div className="page-heading">
          <h1 className="page-title">Inbox</h1>
          <UnreadLine unread={totals.unread} topics={totals.withUnread} />
        </div>
        <Filters
          value={filter}
          onChange={setFilter}
          onMarkAllRead={() => newest && markAll.mutate({ through: newest.seq })}
          markAllDisabled={!newest || totals.unread === 0}
        />
      </header>
      <SetupBanner user={user} />
      <NotifyBanner />
      {noTopics ? (
        <FirstTopic user={user} topics={topics.data ?? []} origin={window.location.origin} />
      ) : (
        <MessageList
          filter={f}
          empty={
            filter === 'all' ? (
              <div className="empty">
                <p>No messages yet.</p>
                <ConnectLead />
              </div>
            ) : (
              <p className="empty">{filter === 'unread' ? 'Nothing unread. You are all caught up.' : filter === 'urgent' ? 'Nothing urgent.' : 'No messages yet.'}</p>
            )
          }
        />
      )}
    </>
  )
}

/**
 * "8 unread across 5 topics": the topics that hold them, not every topic
 * subscribed (the RC1 last pass, item 5); "3 unread in 1 topic"; "0 unread"
 * alone. A phone shows the count alone.
 */
export function UnreadLine({ unread, topics }: { unread: number; topics: number }) {
  return (
    <p className="page-sub">
      {unread} unread
      {unread > 0 && topics > 0 && (
        <span className="hide-phone">
          {' '}
          {topics === 1 ? 'in 1 topic' : `across ${topics} topics`}
        </span>
      )}
    </p>
  )
}

/** The way in for a new server: "Connect a system" (docs/specs/T1a.md, section 5). */
function ConnectLead() {
  return (
    <div className="connect-lead">
      <p>Have something that should notify you, such as a script, Grafana or GitHub? Connect it step by step, and see its first message arrive.</p>
      <Link className="btn btn-primary" to="/connect">
        Connect a system
      </Link>
    </div>
  )
}

/**
 * No topics yet: how to send the first message, only where this person
 * can (lib/firstTopic.ts): with curl to a topic they may send to, or to a
 * free name an admin can make; else the form that makes one, or to ask an
 * admin. Connect a system is offered only where it can end in a message:
 * to someone with no topic to send to who may not make one it would stop
 * at its second step.
 */
export function FirstTopic({ user, topics, origin }: { user: User; topics: Topic[]; origin: string }) {
  const canCreate = user.can_create_topics || user.role === 'admin'
  const first = firstSend(user, topics)
  const to = first.kind === 'ask' ? null : first.topic
  return (
    <div className="empty-first">
      <div className="empty-copy">
        {first.kind !== 'ask' && <ConnectLead />}
        <h2 className="section-title">No topics yet</h2>
        <p className="muted">
          A topic is a channel that messages are sent to.{' '}
          {first.kind === 'topic' ? (
            <>
              You may send to{' '}
              <Link className="mono" to={`/topics/${encodeURIComponent(first.topic)}`}>
                {first.topic}
              </Link>
              : subscribe to it there to have its messages here, then send to it from anything that can send to ntfy.
            </>
          ) : first.kind === 'ask' ? (
            'There is none you may send to yet, and you may not make topics: ask an admin to give you one.'
          ) : to ? (
            'Send a first message to create one, here or from anything that can send to ntfy.'
          ) : (
            'Send a first message below to create one. Its Send to this topic tab then shows how a script or tool sends there.'
          )}
        </p>
        {to && <CodeBox text={`curl -u ${user.username} -d "${FIRST_MESSAGE}" ${origin}/${to}`} />}
        <p className="muted small">{to ? 'curl asks for your password. ' : ''}Public topics you can read are listed under Topics.</p>
      </div>
      {canCreate && <Composer heading="Send a first message" suggest={to} />}
    </div>
  )
}
