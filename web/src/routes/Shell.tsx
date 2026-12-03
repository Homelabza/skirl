// SPDX-License-Identifier: AGPL-3.0-only

import type { ReactNode } from 'react'
import { Outlet } from 'react-router'
import { ApiError } from '../api/client.ts'
import { inboxTotals } from '../api/cache.ts'
import { useEventStream } from '../api/events.ts'
import { useMe, useTopics } from '../api/queries.ts'
import { UpdatePrompt } from '../components/UpdatePrompt.tsx'
import { useAppEffects } from '../push/useAppEffects.ts'
import { usePushSync } from '../push/usePush.ts'
import { useClientReport } from '../push/useClientReport.ts'
import { LimitNotice } from '../components/LimitNotice.tsx'
import { LockNotice } from '../components/LockNotice.tsx'
import { useSessionWatch } from '../session/useSessionWatch.ts'
import { Sidebar } from '../components/Sidebar.tsx'
import { TabBar } from '../components/TabBar.tsx'
import type { User } from '../api/types.ts'
import { ExternalImages, externalImagesAtLoad } from '../lib/externalImages.ts'
import { Loading } from './Root.tsx'

/** The signed-in app: sidebar (or tab bar), the page, the live stream. */
export function Shell() {
  const me = useMe()
  useEventStream(me.isSuccess)
  if (me.isPending) return <Loading />
  // A refresh that failed keeps the page: only a first load that failed is shown.
  if (me.data === undefined) {
    // A 401 has already gone to /login.
    if (me.error instanceof ApiError && me.error.status === 401) return <Loading />
    return (
      <main className="center-message">
        <p role="alert">The server did not answer. Reload the page to try again.</p>
      </main>
    )
  }
  return (
    <AppFrame user={me.data}>
      <Outlet context={me.data} />
    </AppFrame>
  )
}

/**
 * The frame once signed in, with what runs while the app is open (the
 * live stream aside, which its caller opens): the page is children. The
 * admin console draws it too, for a member at one of its addresses.
 */
export function AppFrame({ user, children }: { user: User; children: ReactNode }) {
  const topics = useTopics()
  useAppEffects(inboxTotals(topics.data).unread)
  usePushSync(user)
  useClientReport()
  const lock = useSessionWatch(user)
  return (
    <div className="app">
      <UpdatePrompt />
      <LockNotice warning={lock.warning} stay={lock.stay} />
      <a className="skip-link" href="#main">
        Skip to content
      </a>
      <Sidebar user={user} />
      <main id="main" className="main" tabIndex={-1}>
        <LimitNotice />
        <ExternalImages.Provider value={externalImagesAtLoad(user.load_external_images)}>{children}</ExternalImages.Provider>
      </main>
      <TabBar />
    </div>
  )
}
