// SPDX-License-Identifier: AGPL-3.0-only

import type { Action } from '../api/types.ts'
import { safeUrl } from './links.ts'

// What a message's action button says before it is pressed
// (docs/specs/M6b.md, section 5).

/** Whether http actions can run in this browser, or why not (push/run.ts). */
export type HttpAvailability = 'ok' | 'needs-https' | 'unsupported'

const unavailable = {
  'needs-https': 'Needs HTTPS',
  unsupported: 'Needs a browser with service workers',
} as const

/** The note a button has before it is pressed (it is then disabled), or null. */
export function actionNote(a: Action, http: HttpAvailability): string | null {
  if (a.action === 'broadcast') return 'Works in the Android app only'
  if (a.action === 'http') {
    if (http !== 'ok') return unavailable[http]
    if (!a.id) return 'This action cannot run'
  }
  if (a.action === 'view' && !safeUrl(a.url)) return 'This link is not allowed'
  if (a.action === 'copy' && !a.value) return 'Nothing to copy'
  if (!['view', 'http', 'broadcast', 'copy'].includes(a.action)) return 'Not supported'
  return null
}
