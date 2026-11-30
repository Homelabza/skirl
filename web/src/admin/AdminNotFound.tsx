// SPDX-License-Identifier: AGPL-3.0-only

import { Link, useLocation } from 'react-router'
import { ADMIN_SECTIONS } from './sections.ts'
import { AdminPage } from './AdminPage.tsx'

/**
 * An address under /admin/ the console has no page for, inside its frame:
 * which one, the nearest real page below /admin if there is one, and the
 * console's sections (router.tsx).
 */
export function AdminNotFound({ nearest }: { nearest: (pathname: string) => string }) {
  const { pathname } = useLocation()
  const to = nearest(pathname)
  const below = to.startsWith('/admin/') ? to : null
  return (
    <AdminPage
      title="Nothing here"
      sub={
        <>
          The admin console has no page at <code className="mono not-found-path">{pathname}</code>.
        </>
      }
    >
      <div className="diag-body">
        {below && (
          <p>
            The nearest page is{' '}
            <Link to={below} className="mono">
              {below}
            </Link>
            .
          </p>
        )}
        <nav aria-label="Admin sections">
          <p className="muted">The admin sections:</p>
          <ul className="not-found-sections">
            {ADMIN_SECTIONS.map(([path, label]) => (
              <li key={path}>
                <Link to={path}>{label}</Link>
              </li>
            ))}
          </ul>
        </nav>
      </div>
    </AdminPage>
  )
}
