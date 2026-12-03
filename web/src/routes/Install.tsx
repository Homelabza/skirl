// SPDX-License-Identifier: AGPL-3.0-only

import { useEventStream } from '../api/events.ts'
import { Link } from 'react-router'
import { ApiError } from '../api/client.ts'
import { useMe } from '../api/queries.ts'
import { NotificationsCard } from '../components/NotificationsCard.tsx'
import { ThemeSwitch } from '../components/ThemeSwitch.tsx'
import { Wordmark } from '../components/Wordmark.tsx'
import { useTitle } from '../lib/title.ts'
import { useClientReport } from '../push/useClientReport.ts'
import { Loading } from './Root.tsx'

/**
 * Where the QR code and the install link land: the notification card for
 * this device, full page. Signing in comes first.
 */
export function Install() {
  useTitle('Notifications on this device')
  const me = useMe()
  // The live stream: the test's receipt shows as it arrives (api/live.ts).
  useEventStream(me.isSuccess)
  if (me.isPending || (me.error instanceof ApiError && me.error.status === 401)) return <Loading />
  if (me.data === undefined) {
    return (
      <main className="center-message">
        <p role="alert">The server did not answer. Reload the page to try again.</p>
      </main>
    )
  }
  return <SignedInInstall />
}

function SignedInInstall() {
  useClientReport()
  return (
    <div className="auth install">
      <header className="auth-header">
        <Wordmark />
        <ThemeSwitch className="auth-theme" />
      </header>
      <main className="install-main">
        <NotificationsCard />
        <p className="muted install-after">
          <Link to="/inbox">Go to the inbox</Link>
        </p>
      </main>
    </div>
  )
}
