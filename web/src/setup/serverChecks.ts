// SPDX-License-Identifier: AGPL-3.0-only

// The server checks (internal/diagnostics) as every admin page sums them
// up (docs/specs/T3.md, item 4): Diagnostics' headline, Overview's line and
// the Admin link's count all come from serverVerdict, over the same list:
// the last run, as GET /api/v1/admin/diagnostics gives it. Each check has a
// card on Diagnostics (SERVER_CHECKS), so no check counts where it cannot
// be seen; serverChecks.test.ts fails for a check in the code without one.

import { isOld } from '../api/setup.ts'
import type { CheckStatus, DiagnosticsState, ServerCheck } from '../api/types.ts'
import { ago } from '../lib/ago.ts'

export type ServerCheckId = ServerCheck['id']

/** The cards of Diagnostics, in their order. */
export type CardId = 'database' | 'https' | 'live' | 'push' | 'devices' | 'deliveries'

/** Each server check: its short name and the card it sits behind. */
export const SERVER_CHECKS: Record<ServerCheckId, { name: string; card: CardId }> = {
  database: { name: 'Database', card: 'database' },
  'trusted-proxies': { name: 'Trusted proxies', card: 'live' },
  // RC6: what the request limit refused in the last hour, and whose it was.
  requests: { name: 'Requests', card: 'live' },
  'push-keys': { name: 'Push keys', card: 'push' },
  'push-reach': { name: 'Push services', card: 'push' },
  devices: { name: 'Devices', card: 'devices' },
  'device-sign-ins': { name: 'Device sign-ins', card: 'devices' },
  deliveries: { name: 'Deliveries', card: 'deliveries' },
  // SEC3 AUTHZ6: an admin's tool refused on a topic a member runs.
  'admin-sends': { name: 'Admin tokens', card: 'deliveries' },
}

const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`

/** A check that needs attention: it warns or fails (skipped does not). */
export const needsAttention = (c: { status: string }) => c.status === 'warn' || c.status === 'fail'

/** How a status is drawn: its icon (status is never colour alone, docs/SPEC.md, section 11), and whether it is marked as a problem. */
export type StatusLook = { icon: 'ok' | 'warning' | 'failed'; problem: boolean }

/**
 * How a check's status, or the worst of several, is drawn on every admin
 * page: a check that fails is a red cross, one that warns an amber
 * triangle, both marked as a problem; one skipped (not checked) the
 * triangle, unmarked; one that passes a tick; one still running, nothing
 * yet. Diagnostics' cards and check lines, and Overview's line, all draw
 * theirs with it, so one state never shows two ways (the polish list
 * before 1.0.0: a person not receiving was a red cross on Overview and an
 * amber triangle on the Devices card).
 */
export function statusLook(s: CheckStatus): StatusLook
export function statusLook(s: CheckStatus | 'running'): StatusLook | null
export function statusLook(s: CheckStatus | 'running'): StatusLook | null {
  if (s === 'running') return null
  return { icon: s === 'pass' ? 'ok' : s === 'fail' ? 'failed' : 'warning', problem: s === 'warn' || s === 'fail' }
}

export type ServerVerdict = {
  /** The checks of the run shown as current; null while there is none. */
  checks: ServerCheck[] | null
  failing: ServerCheck[]
  warning: ServerCheck[]
  /** People with no device receiving (GET /admin/devices). */
  notReceiving: number
  /**
   * The line's own status, the worst of what it names: a check that fails,
   * one that warns or a person not receiving (as the devices check warns
   * for them), else pass; skipped, not checked, while no run is current.
   */
  status: CheckStatus
  /** Its icon, from statusLook. */
  kind: StatusLook['icon']
  /** What both pages say, in the same words. */
  text: string
}

/**
 * The verdict on the server checks. A run older than half an hour is not
 * current: the page that asked for it started a new one (running), and the
 * verdict waits for it (docs/specs/T1a.md, section 2).
 */
export function serverVerdict(state: DiagnosticsState | undefined, notReceiving: number, now: Date): ServerVerdict {
  const last = state?.last ?? null
  const old = isOld(last, now.getTime())
  const checks = last && !old ? last.checks : null
  const failing = checks?.filter((c) => c.status === 'fail') ?? []
  const warning = checks?.filter((c) => c.status === 'warn') ?? []
  const problems = [...failing, ...warning]
  // A person not receiving is what the devices check warns about: a
  // warning here too, never more (it was failed here, a warning on the card).
  const status: CheckStatus = failing.length > 0 ? 'fail' : warning.length > 0 || notReceiving > 0 ? 'warn' : !checks ? 'skipped' : 'pass'
  const kind = statusLook(status).icon
  let first: string
  if (!checks && state?.running) {
    first = 'Checking the server…'
  } else if (!checks) {
    first = last ? `The last server checks are from ${ago(last.at, now)}: run them again to see how it is now.` : 'The server checks have not run yet.'
  } else if (problems.length === 0) {
    first = 'The server checks pass.'
  } else {
    // In the order of the cards, so the names read as the page does.
    const ids = Object.keys(SERVER_CHECKS) as ServerCheckId[]
    const names = problems
      .map((c) => c.id)
      .sort((a, b) => ids.indexOf(a) - ids.indexOf(b))
      .map((id) => SERVER_CHECKS[id]?.name ?? id)
    first = `${plural(problems.length, 'server check needs', 'server checks need')} attention: ${names.join(', ')}.`
  }
  const people = notReceiving > 0 ? ` ${plural(notReceiving, 'person is', 'people are')} not receiving notifications.` : ''
  return { checks, failing, warning, notReceiving, status, kind, text: first + people }
}

/** The Admin link's count: failing server checks plus people not receiving. */
export function attentionCount(v: ServerVerdict): number {
  return v.failing.length + v.notReceiving
}
