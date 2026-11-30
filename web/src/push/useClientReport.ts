// SPDX-License-Identifier: AGPL-3.0-only

import { useEffect } from 'react'
import { api } from '../api/client.ts'
import { platformOf, type CardState } from './state.ts'
import { usePush } from './usePush.ts'

/** The card state as the server's client_seen records it. */
export const REPORTED: Record<CardState, string> = {
  'needs-https': 'insecure',
  install: 'not_installed',
  unsupported: 'unsupported',
  ask: 'off',
  blocked: 'blocked',
  on: 'on',
}

let reported = false

/**
 * Tells the server, once per start, what this browser can do about
 * notifications, so Diagnostics can say why someone is not receiving.
 */
export function useClientReport() {
  const push = usePush()
  useEffect(() => {
    if (!push.loaded || reported) return
    reported = true
    const p = platformOf(navigator.userAgent, navigator.maxTouchPoints)
    void api<void>('/clients/seen', {
      method: 'POST',
      body: { platform: `${p.browser} on ${p.os}`, installed: push.standalone, push: REPORTED[push.state] },
    }).catch(() => {
      reported = false // try again on the next start of a page
    })
  }, [push.loaded, push.standalone, push.state])
}
