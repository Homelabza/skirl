// SPDX-License-Identifier: AGPL-3.0-only

import type { Attachment } from '../api/types.ts'
import { DAY_MS, formatDuration, HOUR_MS, MINUTE_MS } from './duration.ts'

/** Types the server serves inline and the app shows as a picture. */
const PICTURES = new Set(['image/png', 'image/jpeg', 'image/gif', 'image/webp'])

/** Where the app fetches this server's files: with its session, which must
 * still be able to read the file's topic (SEC3 AUTHZ7). /file/ answers only
 * a password or token there, which a page's picture cannot send. */
const FILES = '/api/v1/files/'

/** A file stored on this server (its link is a path here). */
export function isOwnFile(a: Attachment): boolean {
  return a.url.startsWith(FILES) || a.url.startsWith('/file/')
}

/**
 * The app's path for a file on this server that a URL names (/file/… or
 * /api/v1/files/…), or null. A /file/ link a message names (a Markdown
 * picture, an icon) is fetched through /api/v1/files/.
 */
export function ownFile(src: string | undefined, origin = globalThis.location?.origin ?? 'http://skirl.invalid'): string | null {
  if (!src) return null
  try {
    const u = new URL(src, origin)
    if (u.origin !== origin || u.search || u.hash) return null
    if (u.pathname.startsWith('/file/')) return FILES + u.pathname.slice('/file/'.length)
    return u.pathname.startsWith(FILES) ? u.pathname : null
  } catch {
    return null
  }
}

export function isPicture(a: Attachment): boolean {
  return isOwnFile(a) && !!a.type && PICTURES.has(a.type)
}

export function isExpired(a: Attachment, now: Date): boolean {
  return !!a.expires && a.expires * 1000 <= now.getTime()
}

/** 812 bytes, 14 KB, 3.2 MB. */
export function fileSize(n: number): string {
  if (n < 1024) return `${n} bytes`
  if (n < 1024 * 1024) return `${Math.round(n / 1024)} KB`
  return `${(n / 1024 / 1024).toFixed(1)} MB`
}

/** "6 days left", "3 hours left", "1 minute left", "expired": to the nearest minute, hour or day. */
export function timeLeft(expires: number, now: Date): string {
  const ms = expires * 1000 - now.getTime()
  if (ms <= 0) return 'expired'
  const unit = ms < HOUR_MS ? MINUTE_MS : ms < 2 * DAY_MS ? HOUR_MS : DAY_MS
  return `${formatDuration(Math.max(1, Math.round(ms / unit)) * unit)} left`
}
