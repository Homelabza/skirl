// SPDX-License-Identifier: AGPL-3.0-only

import { Link, useLocation } from 'react-router'
import { useTitle } from '../lib/title.ts'

/**
 * An address the app has no page for: one page wherever the address is and
 * whoever asks (docs/specs/P1.md, section 1, decision 3), drawn inside the
 * frame the person is in, as a missing topic or message is (TopicPage,
 * MessageLink): which address, and a link to where they most likely meant
 * to go, the nearest real page above it (router.tsx's nearestPage), else
 * the inbox. A member at an admin address gets this page too, with the
 * inbox (routes/AdminShell.tsx). Signed out, the frame sends the person to
 * sign in first, and back here after.
 */
export function NotFound({ nearest }: { nearest: (pathname: string) => string }) {
  useTitle('Nothing here')
  const { pathname } = useLocation()
  const to = nearest(pathname)
  return (
    <div className="page-message">
      <h1 className="page-title">Nothing here</h1>
      <p className="muted">
        Skirl has no page at <code className="mono not-found-path">{pathname}</code>.
      </p>
      <p>
        {to === '/' || to === '/inbox' ? (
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
    </div>
  )
}
