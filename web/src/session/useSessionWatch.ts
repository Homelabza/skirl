// SPDX-License-Identifier: AGPL-3.0-only

import { useQueryClient } from '@tanstack/react-query'
import { useCallback, useEffect, useRef, useState } from 'react'
import { useNavigate } from 'react-router'
import { api, ApiError } from '../api/client.ts'
import type { SessionInfo, User } from '../api/types.ts'
import { type Answer, hearTabs, SessionWatch, tellTabs } from './lock.ts'

async function ask<T>(fn: () => Promise<T>, pick: (t: T) => SessionInfo | undefined): Promise<Answer> {
  try {
    return pick(await fn()) ?? null
  } catch (err) {
    // Locked (40140), or ended meanwhile (40101): either way, the sign-in screen.
    if (err instanceof ApiError && err.status === 401) return 'locked'
    return null // offline: nothing is known
  }
}

/** Where the person is, to come back to after signing in. */
function here(): string {
  const { pathname, search } = window.location
  return pathname + search
}

/**
 * The signed-in app's side of the lock (lock.ts): reports use, warns a
 * minute before the lock, and goes to the sign-in screen when the session
 * locks or is signed out in another tab. Returns whether the warning shows
 * and "Stay signed in".
 */
export function useSessionWatch(user: User): { warning: boolean; stay: () => void } {
  const qc = useQueryClient()
  const navigate = useNavigate()
  const [warning, setWarning] = useState(false)
  const watch = useRef<SessionWatch | null>(null)
  const kind = user.session?.kind
  // What the server last said when the watch starts; later answers come from the watch's own requests.
  const initial = useRef(user.session)
  useEffect(() => {
    initial.current = user.session
  })
  useEffect(() => {
    if (!kind) return
    const w = new SessionWatch({
      now: () => Date.now(),
      setTimer: (fn, ms) => window.setTimeout(fn, ms),
      clearTimer: (t) => window.clearTimeout(t as number),
      report: () => ask(() => api<SessionInfo>('/auth/activity', { method: 'POST', allow401: true }), (s) => s),
      check: () => ask(() => api<User>('/auth/me', { allow401: true }), (u) => u.session),
      post: tellTabs,
      warn: setWarning,
      ended: (why) => {
        qc.clear()
        void navigate(why === 'locked' ? `/login?next=${encodeURIComponent(here())}` : '/login', { replace: true })
      },
    })
    watch.current = w
    w.start(initial.current)
    const stopTabs = hearTabs((m) => w.receive(m))
    const use = () => w.used()
    const shown = () => {
      if (document.visibilityState === 'visible') w.used()
    }
    const opts = { capture: true, passive: true }
    window.addEventListener('pointerdown', use, opts)
    window.addEventListener('keydown', use, opts)
    window.addEventListener('touchstart', use, opts)
    document.addEventListener('visibilitychange', shown)
    // Opening the app is use.
    if (document.visibilityState === 'visible') w.used()
    return () => {
      w.stop()
      stopTabs()
      window.removeEventListener('pointerdown', use, opts)
      window.removeEventListener('keydown', use, opts)
      window.removeEventListener('touchstart', use, opts)
      document.removeEventListener('visibilitychange', shown)
      watch.current = null
    }
    // One watch for the session; a new user object with the same session keeps it.
  }, [kind, user.id, qc, navigate])
  const stay = useCallback(() => watch.current?.stay(), [])
  return { warning, stay }
}
