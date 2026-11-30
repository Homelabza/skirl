// SPDX-License-Identifier: AGPL-3.0-only

import type { Token } from '../api/types.ts'

export function rights(t: Pick<Token, 'can_read' | 'can_publish'>): string {
  return t.can_read && t.can_publish ? 'Read and send' : t.can_read ? 'Read only' : 'Send only'
}

/** Where a token was made, in words; '' when that was not recorded (an older token). */
export function madeBy(t: Pick<Token, 'made_by'>): string {
  switch (t.made_by) {
    case 'session':
      return 'made in the app'
    case 'password':
      return 'made with a password'
    case 'command':
      return 'made on the server'
    default:
      return ''
  }
}

export function tokenState(t: Token, now: number): 'active' | 'expired' | 'revoked' {
  if (t.revoked_at) return 'revoked'
  if (t.expires_at && t.expires_at <= now) return 'expired'
  return 'active'
}
