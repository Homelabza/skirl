// SPDX-License-Identifier: AGPL-3.0-only

import { Navigate, Outlet, useLocation } from 'react-router'
import { useSetupState } from '../api/queries.ts'

/**
 * While no admin exists every route leads to /setup. Once one does, /setup
 * is the wizard for admins (it sends everyone else on).
 */
export function Root() {
  const setup = useSetupState()
  const { pathname } = useLocation()
  if (setup.isPending) return <Loading />
  if (setup.isError) {
    return (
      <main className="center-message">
        <p role="alert">The server did not answer. Reload the page to try again.</p>
      </main>
    )
  }
  if (setup.data.needs_admin && pathname !== '/setup') return <Navigate to="/setup" replace />
  return <Outlet />
}

export function Loading() {
  return (
    <main className="center-message" aria-busy="true">
      <p className="muted">Loading…</p>
    </main>
  )
}
