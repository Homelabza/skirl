// SPDX-License-Identifier: AGPL-3.0-only

import type { SessionKind } from '../api/types.ts'
import { formatDuration, SECOND_MS } from '../lib/duration.ts'

// How the lock and the sessions read (docs/help/your-settings.md,
// "Signing in and the lock").

/** "Lock after" choices besides Never, in seconds (the server's auth.LockChoices). */
export const LOCK_CHOICES = [900, 3600, 28800, 86400, 604800]

/** 900 → "15 minutes", 86400 → "1 day"; 0 → "Never". */
export function lockText(seconds: number): string {
  return seconds <= 0 ? 'Never' : formatDuration(seconds * SECOND_MS)
}

/** Where a session was made, as the lists say it. */
export const KIND_TEXT: Record<SessionKind, string> = {
  browser: 'Browser tab',
  shared: 'Shared computer',
  installed: 'Installed app',
  legacy: 'Signed in before this version',
}

/** What each kind does about the lock. */
export const KIND_RULE: Record<SessionKind, string> = {
  browser: 'Locks after the time chosen; ends 30 days after sign-in.',
  shared: 'Locks after 15 minutes; ends when the browser closes, or after 8 hours.',
  installed: 'Never locks; stays signed in until signed out.',
  legacy: 'Becomes a browser tab or the installed app the next time Skirl opens there.',
}
