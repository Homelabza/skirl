// SPDX-License-Identifier: AGPL-3.0-only

// Titles and short texts for the checks, shared by the wizard and
// Diagnostics.

import type { CheckStatus, ServerCheck } from '../api/types.ts'
import type { CheckId, Result } from './checks.ts'
import { looksDirect, PROXY_NAMES, type ProxyKind } from './proxy.ts'
import type { Connection } from './run.ts'
import { type StatusLook, statusLook } from './serverChecks.ts'

/** Each check's title: when it passes, and when it does not. */
export const TITLES: Record<CheckId, [string, string]> = {
  https: ['HTTPS is in use', 'Not on HTTPS'],
  address: ['This is the public address', 'Opened at another address'],
  host: ['The proxy passes the address on', 'The proxy rewrites the address'],
  scheme: ['The server knows you use HTTPS', 'HTTPS is not passed on'],
  'visitor-address': ['Visitor addresses are passed through', 'Visitor addresses do not get through'],
  websocket: ['Live connection gets through', 'Live connection is blocked by the proxy'],
  stream: ['Messages stream without delay', 'The proxy holds messages back'],
  clock: ['The clocks agree', 'The clocks differ'],
}

export const SERVER_TITLES: Record<ServerCheck['id'], [string, string]> = {
  database: ['The database is writable', 'The database cannot be written'],
  'trusted-proxies': ['Only your proxy is trusted', 'Every private network is a trusted proxy'],
  'push-keys': ['Push keys are in place', 'Push keys are not usable'],
  'push-reach': ['Push services answer', 'Push services cannot be reached'],
  devices: ['Every person has a device receiving', 'Some people are not receiving'],
  'device-sign-ins': ['Every device is tied to a sign-in', 'Some devices need Skirl opened once'],
  deliveries: ['Notifications are getting through', 'Notifications are failing'],
  'admin-sends': ["No admin's token is refused on a member's topic", "An admin's token was refused on a member's topic"],
  requests: ['No request was refused in the last hour', 'Requests were refused'],
}

export function titleOf(r: Result): string {
  return TITLES[r.id][r.status === 'pass' ? 0 : 1]
}

export function serverTitleOf(c: ServerCheck): string {
  // The database works, but other users can read its folder (SEC2 DATA3).
  if (c.id === 'database' && c.status === 'warn') return DATA_FOLDER_OPEN
  return SERVER_TITLES[c.id][c.status === 'pass' || c.status === 'skipped' ? 0 : 1]
}

/** The database check's title when it warns: written, but not private. */
export const DATA_FOLDER_OPEN = 'The data folder is readable by other users'

/** A check line's icon: statusLook's, as the cards and Overview's line have it. */
export function iconFor(s: CheckStatus | 'running'): StatusLook['icon'] | null {
  return statusLook(s)?.icon ?? null
}

export function hostnameOf(baseURL: string, fallback = window.location.hostname): string {
  try {
    return new URL(baseURL).hostname
  } catch {
    return fallback
  }
}

/** "browser → nginx → server", or "browser → server" with no proxy in sight. */
export function pathOf(conn: Connection | null, proxy?: ProxyKind): string {
  if (!conn?.probe) return 'browser → server'
  if (looksDirect(conn.probe.probe, conn.probe)) return 'browser → server'
  const k = proxy ?? conn.proxy
  return `browser → ${k === 'unknown' ? 'proxy' : PROXY_NAMES[k]} → server`
}
