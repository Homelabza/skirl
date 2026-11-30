// SPDX-License-Identifier: AGPL-3.0-only

import { Link, useLocation } from 'react-router'

/**
 * An address the app has no page for: which one, and the nearest real page
 * (router.tsx's nearestPage). Under /admin/ the console shows its own
 * (admin/AdminNotFound.tsx).
 */
export function NotFound({ nearest }: { nearest: (pathname: string) => string }) {
  const { pathname } = useLocation()
  const to = nearest(pathname)
  return (
    <main className="center-message">
      <h1 className="page-title">Nothing here</h1>
      <p>
        Skirl has no page at <code className="mono not-found-path">{pathname}</code>.
      </p>
      <p className="muted">
        {to === '/' ? (
          <Link to="/inbox">Go to the inbox</Link>
        ) : (
          <>
            The nearest page is{' '}
            <Link to={to} className="mono">
              {to}
            </Link>
            . Or <Link to="/inbox">go to the inbox</Link>.
          </>
        )}
      </p>
    </main>
  )
}
