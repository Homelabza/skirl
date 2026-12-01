// SPDX-License-Identifier: AGPL-3.0-only

import { LearnMore } from '../components/LearnMore.tsx'
import { useEffect, useRef } from 'react'
import { Link, useNavigate, useOutletContext, useSearchParams } from 'react-router'
import { useSubscription, useTopics } from '../api/queries.ts'
import type { Topic, User } from '../api/types.ts'
import { Composer } from '../components/Composer.tsx'
import { freeName } from '../lib/firstTopic.ts'
import { useTitle } from '../lib/title.ts'
import { VISIBILITY } from '../lib/topics.ts'

/** Every topic the user can use, subscribed or not. */
export function Topics() {
  const user = useOutletContext<User>()
  const topics = useTopics()
  const [params] = useSearchParams()
  const navigate = useNavigate()
  const composer = useRef<HTMLDivElement>(null)
  const canCreate = user.can_create_topics || user.role === 'admin'
  useTitle('Topics')
  useEffect(() => {
    if (params.get('new') && composer.current) {
      composer.current.scrollIntoView({ block: 'start' })
      composer.current.querySelector('input')?.focus()
    }
  }, [params])

  return (
    <>
      <header className="page-header">
        <div className="page-heading">
          <h1 className="page-title">Topics</h1>
          <p className="page-sub">
            Subscribe to put a topic in your inbox. <LearnMore page="topics" />
          </p>
        </div>
        <Link className="btn btn-primary" to="/connect">
          Connect a system
        </Link>
      </header>
      <div className="topics-layout">
        <section aria-label="Your topics" className="topic-table">
          {topics.isPending && <p className="list-status">Loading…</p>}
          {topics.isSuccess && topics.data.length === 0 && <p className="empty">There are no topics you can use yet.</p>}
          <ul className="topic-list">
            {topics.data?.map((t) => <TopicItem key={t.name} topic={t} />)}
          </ul>
        </section>
        {canCreate && (
          <div className="topics-new" ref={composer}>
            <Composer
              heading="New topic"
              intro="A topic is created by its first message."
              suggest={user.role === 'admin' && topics.isSuccess ? freeName(topics.data) : null}
              onSent={(name) => navigate(`/topics/${encodeURIComponent(name)}`)}
            />
          </div>
        )}
      </div>
    </>
  )
}

function TopicItem({ topic: t }: { topic: Topic }) {
  const sub = useSubscription(t.name)
  return (
    <li className="topic-item">
      <div className="topic-item-main">
        <Link className="topic-item-name" to={`/topics/${encodeURIComponent(t.name)}`}>
          {t.name}
        </Link>
        <span className="topic-item-meta">
          {[t.display_name, VISIBILITY[t.visibility], t.can_read ? null : 'Send only'].filter(Boolean).join(' · ')}
        </span>
      </div>
      {t.subscribed && t.unread > 0 && <span className="topic-item-count">{t.unread} unread</span>}
      {t.can_read && (
        <button
          type="button"
          className={`btn ${t.subscribed ? 'btn-outline' : 'btn-primary'}`}
          disabled={sub.isPending}
          aria-label={`${t.subscribed ? 'Unsubscribe from' : 'Subscribe to'} ${t.name}`}
          onClick={() => sub.mutate(!t.subscribed)}
        >
          {t.subscribed ? 'Unsubscribe' : 'Subscribe'}
        </button>
      )}
    </li>
  )
}
