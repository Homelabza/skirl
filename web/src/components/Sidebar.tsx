// SPDX-License-Identifier: AGPL-3.0-only

import { Link, NavLink, useLocation, useNavigate, useSearchParams } from 'react-router'
import { inboxTotals } from '../api/cache.ts'
import { useTopics } from '../api/queries.ts'
import type { User } from '../api/types.ts'
import { AccountMenu } from './AccountMenu.tsx'
import { SidebarPushStatus } from './SidebarPushStatus.tsx'
import { ThemeSwitch } from './ThemeSwitch.tsx'
import { Wordmark } from './Wordmark.tsx'
import { Field } from './Field.tsx'
import { searchProblem } from '../lib/highlight.ts'
import { useAdminCount } from '../setup/useAdminCount.ts'

/**
 * The desktop sidebar (hidden below 720 px, where the tab bar takes over).
 * One rhythm for every row (docs/specs/T1a-ui.md, section 3): Inbox and
 * Urgent; the topics; Help and Admin, a group apart by the same gap.
 */
export function Sidebar({ user }: { user: User }) {
  const topics = useTopics()
  const totals = inboxTotals(topics.data)
  const subscribed = (topics.data ?? []).filter((t) => t.subscribed && t.can_read)
  const location = useLocation()
  const [params] = useSearchParams()
  const onInbox = location.pathname === '/inbox'
  const filter = params.get('filter')
  return (
    <nav className="sidebar" aria-label="Main">
      <Wordmark />
      <SearchField />
      <div className="nav-group">
        <Link className="nav-link" to="/inbox" aria-current={onInbox && filter !== 'urgent' ? 'page' : undefined}>
          <span>Inbox</span>
          {totals.unread > 0 && (
            <span className="nav-count accent" aria-label={`${totals.unread} unread`}>
              {totals.unread}
            </span>
          )}
        </Link>
        <Link className="nav-link" to="/inbox?filter=urgent" aria-current={onInbox && filter === 'urgent' ? 'page' : undefined}>
          <span>Urgent</span>
          {totals.urgent > 0 && (
            <span className="nav-count urgent" aria-label={`${totals.urgent} unread urgent`}>
              {totals.urgent}
            </span>
          )}
        </Link>
      </div>
      <div className="nav-group">
        <div className="nav-heading">
          <NavLink to="/topics" end className="nav-heading-link">
            Topics
          </NavLink>
          {user.can_create_topics || user.role === 'admin' ? (
            <Link className="nav-new" to="/topics?new=1">
              + New topic
            </Link>
          ) : null}
        </div>
        <NavLink className="nav-link nav-connect" to="/connect">
          <span>Connect a system</span>
        </NavLink>
        {subscribed.length === 0 && topics.isSuccess && <p className="nav-empty">No topics in your inbox yet.</p>}
        {subscribed.map((t) => (
          <NavLink key={t.name} className="nav-topic" to={`/topics/${encodeURIComponent(t.name)}`}>
            <span className="nav-topic-name">{t.name}</span>
            {t.unread > 0 && (
              <span className="nav-topic-count" aria-label={`${t.unread} unread`}>
                {t.unread}
              </span>
            )}
          </NavLink>
        ))}
      </div>
      <div className="nav-group">
        <NavLink className="nav-link" to="/help">
          <span>Help</span>
        </NavLink>
        {user.role === 'admin' && <AdminLink />}
      </div>
      <div className="sidebar-foot">
        <SidebarPushStatus />
        <ThemeSwitch />
        <AccountMenu user={user} />
      </div>
    </nav>
  )
}

/** Admins only: the admin area, with what needs attention. */
function AdminLink() {
  const count = useAdminCount(true)
  return (
    <NavLink className="nav-link" to="/admin/diagnostics">
      <span>Admin</span>
      {count > 0 && (
        <span className="nav-count accent" aria-label={`${count} need attention`}>
          {count}
        </span>
      )}
    </NavLink>
  )
}

/**
 * Typing goes to /search, which keeps the query in the URL. On /search the
 * field shows the URL's query; elsewhere it is empty. No local state, so
 * the field keeps focus while the page changes under it.
 */
function SearchField() {
  const location = useLocation()
  const navigate = useNavigate()
  const [params] = useSearchParams()
  const onSearch = location.pathname === '/search'
  const value = onSearch ? (params.get('q') ?? '') : ''
  const problem = searchProblem(value)
  const go = (q: string) => navigate(q ? `/search?q=${encodeURIComponent(q)}` : '/search', { replace: onSearch })
  return (
    <form
      role="search"
      className="sidebar-search"
      onSubmit={(e) => {
        e.preventDefault()
        go(value)
      }}
    >
      <Field label="Search" error={problem}>
        {(p) => (
          <input {...p} className="input" type="search" placeholder="Title, text, tags" value={value} aria-invalid={problem !== null} onChange={(e) => go(e.target.value)} />
        )}
      </Field>
    </form>
  )
}
