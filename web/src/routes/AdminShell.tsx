// SPDX-License-Identifier: AGPL-3.0-only

import { Link, NavLink, Outlet } from 'react-router'
import { ApiError } from '../api/client.ts'
import { useEventStream } from '../api/events.ts'
import { useMe } from '../api/queries.ts'
import { LimitNotice } from '../components/LimitNotice.tsx'
import { ThemeSwitch } from '../components/ThemeSwitch.tsx'
import { Wordmark } from '../components/Wordmark.tsx'
import { useClientReport } from '../push/useClientReport.ts'
import { useAdminCount } from '../setup/useAdminCount.ts'
import { ADMIN_SECTIONS } from '../admin/sections.ts'
import { NotFound } from './NotFound.tsx'
import { Loading } from './Root.tsx'
import { AppFrame } from './Shell.tsx'

/** Nothing under /admin is a page for a member: the likely place is the inbox. */
const inbox = () => '/'

/**
 * The admin console's frame (docs/design/mockups/admin-diagnostics-*.html).
 * A member at any of its addresses sees what any address without a page
 * shows them, in the app's frame (docs/specs/P1.md, section 1, decision 3):
 * the server refuses them its answers all the same.
 */
export function AdminShell() {
  const me = useMe()
  const admin = me.data?.role === 'admin'
  useEventStream(me.isSuccess)
  useClientReport()
  const count = useAdminCount(admin)
  if (me.isPending || (me.error instanceof ApiError && me.error.status === 401)) return <Loading />
  // A refresh that failed keeps the page: only a first load that failed is shown.
  if (me.data === undefined) {
    return (
      <main className="center-message">
        <p role="alert">The server did not answer. Reload the page to try again.</p>
      </main>
    )
  }
  if (!admin) {
    return (
      <AppFrame user={me.data}>
        <NotFound nearest={inbox} />
      </AppFrame>
    )
  }
  return (
    <div className="admin">
      <a className="skip-link" href="#main">
        Skip to content
      </a>
      <nav className="admin-nav" aria-label="Admin">
        <div className="admin-nav-inner">
          <div className="admin-brand">
            <Wordmark />
            <span className="admin-chip">admin</span>
          </div>
          <div className="admin-links">
            {ADMIN_SECTIONS.map(([to, label]) => (
              <NavLink key={to} className="nav-link" to={to}>
                <span>{label}</span>
                {to === '/admin/diagnostics' && count > 0 && (
                  <span className="nav-count accent" aria-label={`${count} need attention`}>
                    {count}
                  </span>
                )}
              </NavLink>
            ))}
          </div>
          <div className="admin-foot">
            <ThemeSwitch />
            <Link className="nav-link" to="/inbox">
              Back to inbox
            </Link>
          </div>
        </div>
      </nav>
      <main id="main" className="admin-main" tabIndex={-1}>
        <LimitNotice />
        <Outlet context={me.data} />
      </main>
    </div>
  )
}
