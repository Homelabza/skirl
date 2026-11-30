// SPDX-License-Identifier: AGPL-3.0-only

import { useQueryClient } from '@tanstack/react-query'
import { useNavigate } from 'react-router'
import { useLogout } from '../api/queries.ts'
import { refreshLocal } from '../push/usePush.ts'
import { forgetHere, markSignedOut } from '../session/forget.ts'
import { startSigningOut, tellTabs } from '../session/lock.ts'

/**
 * Signs out: the server ends the session and, with it, this browser's
 * device, so nothing more is pushed here (DEV1). Nothing of the person's
 * is in the browser's HTTP cache (every such answer is no-store, DEV2),
 * and the app forgets at once what it keeps itself: the notifications
 * shown, the app badge and "Always allow" for action buttons
 * (session/forget.ts). The other tabs go to the sign-in screen, what the
 * app held in memory is forgotten, and a page of this person's kept in the
 * back/forward cache does not come back. Nothing here waits on anything
 * but the server's answer, which is immediate (SEC3, A1). The browser
 * keeps its push subscription, so signing in again as the same person
 * turns notifications back on here without asking again (push/usePush.ts,
 * usePushSync).
 */
export function useSignOut() {
  const logout = useLogout()
  const navigate = useNavigate()
  const qc = useQueryClient()
  return () => {
    const done = startSigningOut()
    void forgetHere()
    logout.mutate(undefined, {
      onSettled: () => {
        markSignedOut()
        tellTabs({ type: 'signed-out' })
        qc.clear()
        void refreshLocal()
        void Promise.resolve(navigate('/login', { replace: true })).finally(done)
      },
    })
  }
}
