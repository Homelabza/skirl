// SPDX-License-Identifier: AGPL-3.0-only

import { lazy, Suspense } from 'react'
import { Link, useLocation, useOutletContext, useParams, useSearchParams } from 'react-router'
import { hasMessage } from '../api/cache.ts'
import { ApiError } from '../api/client.ts'
import { useMarkAllRead, useMessage, useMessages, useSubscription, useTopic } from '../api/queries.ts'
import type { Message, Topic, User } from '../api/types.ts'
import { repeated } from '../api/groups.ts'
import { Composer } from '../components/Composer.tsx'
import { GroupCount } from '../components/GroupParts.tsx'
import { Filters } from '../components/Filters.tsx'
import { toFilter, useFilter } from '../lib/filters.ts'
import { MessageList } from '../components/MessageList.tsx'
import { MessageRow } from '../components/MessageRow.tsx'
import { ScheduledList } from '../components/ScheduledList.tsx'
import { TopicPushControls } from '../components/TopicPushControls.tsx'
import { errorText } from '../lib/errors.ts'
import { formatTime } from '../lib/time.ts'
import { useTitle } from '../lib/title.ts'
import { VISIBILITY } from '../lib/topics.ts'
import { useNow } from '../lib/useNow.ts'
import { AccessTab } from '../topic/AccessTab.tsx'
import { SettingsTab } from '../topic/SettingsTab.tsx'
import { groupingDayText, panelId, type TabId, tabId } from '../topic/topicLib.ts'
import { TopicTabs } from '../topic/TopicTabs.tsx'
import { PHONE, useMediaQuery } from '../lib/useMediaQuery.ts'

// The phone's notification sheet (Base UI's Drawer) is its own chunk: only
// a phone with a subscribed topic open needs it.
const TopicNotificationsSheet = lazy(() => import('../components/TopicNotificationsSheet.tsx').then((m) => ({ default: m.TopicNotificationsSheet })))
// "Send to this topic" too: every sender's steps, the Wazuh integration
// whole among them, are for the people who open that tab, not for every
// first visit (e2e/firstload.spec.ts).
const SendTab = lazy(() => import('../topic/SendTab.tsx').then((m) => ({ default: m.SendTab })))

export function TopicPage() {
  const { name = '' } = useParams()
  const location = useLocation()
  const linked = (location.state as { message?: Message } | null)?.message
  const topic = useTopic(name)
  useTitle(name)
  if (topic.isPending) {
    return (
      <p className="list-status" role="status">
        Loading…
      </p>
    )
  }
  const denied = topic.error instanceof ApiError && (topic.error.status === 403 || topic.error.status === 404)
  // A refresh that failed keeps the page; gone or no longer allowed does not.
  if (topic.data === undefined || denied) {
    return (
      <div className="page-message">
        <h1 className="page-title mono-title">{name}</h1>
        <p className="muted">{denied ? 'This topic does not exist, or you cannot use it.' : <>The topic could not be loaded. {errorText(topic.error)}</>}</p>
        <Link to="/topics">All topics</Link>
      </div>
    )
  }
  return <TopicView key={topic.data.name.toLowerCase()} topic={topic.data} linked={linked} />
}

/** The tabs this caller gets: reading, sending, and running the topic. */
function tabsFor(t: Topic): TabId[] {
  const tabs: TabId[] = []
  if (t.can_read) tabs.push('messages')
  if (t.can_publish) tabs.push('send')
  if (t.can_manage) tabs.push('access', 'settings')
  return tabs
}

function TopicView({ topic: t, linked }: { topic: Topic; linked?: Message }) {
  const user = useOutletContext<User>()
  const [params, setParams] = useSearchParams()
  const sub = useSubscription(t.name)
  const tabs = tabsFor(t)
  const asked = params.get('tab') as TabId | null
  const current: TabId = asked && tabs.includes(asked) ? asked : (tabs[0] ?? 'messages')
  const select = (tab: TabId) =>
    setParams(
      (p) => {
        if (tab === tabs[0]) p.delete('tab')
        else p.set('tab', tab)
        return p
      },
      { replace: true },
    )
  const base = `topic-${t.name.toLowerCase()}`
  const n = t.devices
  // On a phone, a subscribed topic's notification settings sit behind one
  // button (a sheet); on wider screens they stay in the header.
  const phone = useMediaQuery(PHONE)

  return (
    <>
      <header className="page-header topic-header">
        <div className="topic-header-top">
          <div className="page-heading">
            <h1 className="page-title mono-title">{t.name}</h1>
            <ul className="topic-meta" aria-label="About this topic">
              {t.display_name && <li>{t.display_name}</li>}
              <li>{VISIBILITY[t.visibility]}</li>
              {n !== undefined && (
                <li>
                  {n} {n === 1 ? 'device' : 'devices'} subscribed
                </li>
              )}
              <li>Keeps messages {t.retention_days} {t.retention_days === 1 ? 'day' : 'days'}</li>
              {/* What grouping repeats saved here in the last day (RC7). */}
              {t.grouping_24h && t.grouping_24h.repeats > 0 && <li>{groupingDayText(t.grouping_24h)}</li>}
              {!t.can_read && <li>Send only</li>}
              {t.run_by && <li>Run by {t.run_by}</li>}
            </ul>
          </div>
          {t.can_read && phone && t.subscribed && (
            // Its button's room is kept until its code arrives, so the
            // header does not move when it does (e2e/heldChunk.ts).
            <Suspense
              fallback={
                <span className="btn btn-outline topic-sheet-trigger topic-sheet-room" aria-hidden="true">
                  Notifications
                </span>
              }
            >
              <TopicNotificationsSheet topic={t} busy={sub.isPending} onUnsubscribe={() => sub.mutate(false)} />
            </Suspense>
          )}
          {t.can_read && !(phone && t.subscribed) && (
            <div className="topic-header-actions">
              {t.subscribed && <TopicPushControls topic={t} />}
              <button type="button" className="btn btn-outline" disabled={sub.isPending} onClick={() => sub.mutate(!t.subscribed)} aria-pressed={t.subscribed}>
                {t.subscribed ? 'Unsubscribe' : 'Subscribe'}
              </button>
            </div>
          )}
        </div>
        {tabs.length > 1 && <TopicTabs tabs={tabs} current={current} onSelect={select} base={base} />}
      </header>
      <div
        className="topic-panel"
        role={tabs.length > 1 ? 'tabpanel' : undefined}
        id={panelId(base, current)}
        aria-labelledby={tabs.length > 1 ? tabId(base, current) : undefined}
        tabIndex={tabs.length > 1 ? -1 : undefined}
      >
        {current === 'messages' && <MessagesTab topic={t} linked={linked} />}
        {current === 'send' && (
          <div className="topic-layout">
            <Suspense fallback={<p className="muted">Loading…</p>}>
              {/* ?sender=: the sender to show, where "Open your setup" on a sender's help page goes. */}
              <SendTab topic={t} username={user.username} admin={user.role === 'admin'} asked={params.get('sender')} />
            </Suspense>
            {t.can_read && <LatestHere topic={t} onAll={() => select('messages')} />}
          </div>
        )}
        {current === 'access' && <AccessTab topic={t} me={user} />}
        {current === 'settings' && <SettingsTab topic={t} />}
        {tabs.length === 0 && <p className="empty">You cannot read or send to this topic.</p>}
      </div>
    </>
  )
}

function MessagesTab({ topic: t, linked }: { topic: Topic; linked?: Message }) {
  const [filter, setFilter] = useFilter()
  const f = toFilter(filter === 'scheduled' ? 'all' : filter, { topic: t.name })
  const list = useMessages(f, t.can_read)
  const markAll = useMarkAllRead()
  const newest = list.data?.pages[0]?.messages[0]
  // The linked message as the cache has it now (read once opened, gone once
  // deleted), not as the link found it.
  const linkedNow = useMessage(linked?.id ?? '', !!linked)
  const shown = linkedNow.isError ? undefined : (linkedNow.data ?? linked)
  // A message of a repeats group (RC7) that is no longer its group's
  // newest is not a row of the list: it shows here as one message, with
  // its group a press away.
  const linkedElsewhere = shown && !hasMessage(list.data, shown.id) ? shown : undefined
  return (
    <div className="topic-layout">
      <section className="topic-messages" aria-labelledby="messages-h">
        <div className="section-bar">
          <h2 className="section-label" id="messages-h">
            Messages
          </h2>
          <Filters
            value={filter}
            onChange={setFilter}
            scheduled={t.can_publish}
            onMarkAllRead={() => newest && markAll.mutate({ topic: t.name, through: newest.seq })}
            markAllDisabled={!newest || (t.subscribed && t.unread === 0)}
          />
        </div>
        {filter === 'scheduled' && t.can_publish ? (
          <ScheduledList topic={t.name} />
        ) : (
        <MessageList
          filter={f}
          showTopic={false}
          initiallyExpanded={linked?.id}
          before={(expanded, toggle, now) =>
            linkedElsewhere && (
              <section className="day" aria-label="Linked message">
                <h2 className="day-heading">Linked message</h2>
                <MessageRow message={linkedElsewhere} expanded={expanded === linkedElsewhere.id} onToggle={() => toggle(linkedElsewhere.id)} showTopic={false} now={now} oneMessage />
              </section>
            )
          }
          empty={<p className="empty">{filter === 'all' ? 'No messages in this topic yet.' : filter === 'unread' ? 'Nothing unread here.' : 'Nothing urgent here.'}</p>}
        />
        )}
      </section>
      {t.can_publish && (
        <aside className="topic-aside" aria-label="Send a message">
          <Composer topic={t.name} heading="Send a message" />
        </aside>
      )}
    </div>
  )
}

/** The newest three messages, beside the snippets. */
function LatestHere({ topic, onAll }: { topic: Topic; onAll: () => void }) {
  const list = useMessages({ topic: topic.name })
  const now = useNow(60_000)
  const latest = list.data?.pages[0]?.messages.slice(0, 3) ?? []
  return (
    <aside className="topic-aside latest" aria-labelledby="latest-h">
      <h2 className="section-label" id="latest-h">
        Latest here
      </h2>
      {latest.length === 0 && <p className="muted small">{list.isPending ? 'Loading…' : 'Nothing yet. Send a test message.'}</p>}
      {latest.map((m) => {
        const time = formatTime(m.time, now)
        const g = repeated(m)
        return (
          <article key={m.id} className="latest-item">
            <time className="mono small dim" dateTime={time.iso} title={time.full}>
              {time.label}
            </time>
            <div>
              <h3 className="latest-title">
                {g && <GroupCount group={g} />}
                {m.title || m.message}
              </h3>
              {m.title && <p className="muted small">{m.message}</p>}
            </div>
          </article>
        )
      })}
      <button type="button" className="btn btn-ghost btn-small latest-all" onClick={onAll}>
        All messages in {topic.name}
      </button>
    </aside>
  )
}
