// SPDX-License-Identifier: AGPL-3.0-only

import { useEffect } from 'react'
import { useNavigate } from 'react-router'
import { closeStaleNotifications } from './staleNotifications.ts'

/**
 * While the app is open: the app icon's badge shows the unread total
 * (where the Badging API exists), a click on a notification that found
 * this window (the worker's postMessage) opens the message here, and the
 * notifications of messages deleted meanwhile close whenever the app
 * comes into view.
 */
export function useAppEffects(unread: number) {
  const navigate = useNavigate()
  useEffect(() => {
    const check = () => {
      if (document.visibilityState === 'visible') void closeStaleNotifications().catch(() => undefined)
    }
    check()
    document.addEventListener('visibilitychange', check)
    return () => document.removeEventListener('visibilitychange', check)
  }, [])
  useEffect(() => {
    const nav = navigator as Navigator & { setAppBadge?: (n?: number) => Promise<void>; clearAppBadge?: () => Promise<void> }
    if (!nav.setAppBadge) return
    void (unread > 0 ? nav.setAppBadge(unread) : (nav.clearAppBadge?.() ?? Promise.resolve())).catch(() => undefined)
  }, [unread])
  useEffect(() => {
    if (!('serviceWorker' in navigator)) return
    const on = (e: MessageEvent) => {
      const d = e.data as { type?: string; path?: string } | null
      if (d?.type === 'skirl-navigate' && typeof d.path === 'string' && d.path.startsWith('/') && !d.path.startsWith('//')) {
        navigate(d.path)
      }
    }
    navigator.serviceWorker.addEventListener('message', on)
    // Messages from the worker wait until this is called (addEventListener
    // alone does not start them, unlike onmessage).
    navigator.serviceWorker.startMessages()
    return () => navigator.serviceWorker.removeEventListener('message', on)
  }, [navigate])
}
