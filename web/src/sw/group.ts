// SPDX-License-Identifier: AGPL-3.0-only

// Repeats (docs/specs/RC7.md, section 1; internal/push/groups.go): the
// first message of a group alerts, and later ones update the notification
// already showing, quietly: the same tag, renotify false, silent. What
// each browser does with that is in docs/help/phones.md. Two things are the
// worker's own:
//
// - When the person closes a group's notification (or taps it), the
//   worker tells the server, which then sends nothing more of the group to
//   this device until it ends (POST /api/v1/receipts/{token}/closed, with
//   the token of the push the notification shows).
// - An update can arrive after the person closed the notification and
//   before the server heard (Chromium on a computer reports some
//   dismissals only every 10 minutes). The worker then tells the server,
//   and shows nothing where that is free or cheap, else shows it again,
//   quietly (planUpdate).

import { type Env, safely, type Shown, windows } from './env.ts'
import { sendClosed } from './report.ts'
import { type Engine, engineOf } from './withdraw.ts'

/** A repeats group as a push carries it (data.skirl.group). */
export type Group = { seq: number; count: number; update: boolean }

const TOKEN = /^[A-Za-z0-9_-]{22}$/

function obj(v: unknown): Record<string, unknown> | null {
  return typeof v === 'object' && v !== null && !Array.isArray(v) ? (v as Record<string, unknown>) : null
}

/** A well-formed group, or null. */
export function readGroup(v: unknown): Group | null {
  const g = obj(v)
  if (!g) return null
  const { seq, count, update } = g
  if (typeof seq !== 'number' || !Number.isSafeInteger(seq) || seq <= 0) return null
  if (typeof count !== 'number' || !Number.isSafeInteger(count) || count < 1) return null
  return { seq, count, update: update === true }
}

/**
 * What an update does:
 * - replace: the group's notification is showing (or the worker cannot
 *   tell): replace it in place, quietly.
 * - none: it is not showing (the person closed it): show nothing. On
 *   Chromium that is free while another notification of Skirl shows or a
 *   window of it is in view, and otherwise costs 2 points of a budget a
 *   used site earns 12 of a day; once, as the close report this sends
 *   stops the group's updates. Firefox on Android has no such cost.
 * - quiet: show it again, without a sound. Firefox on a computer, alone
 *   and out of view: a push that shows nothing there costs 1 of 16, and at
 *   0 the subscription is dropped. WebKit and anything unknown: a push
 *   that shows nothing counts against the site (three and it is
 *   unsubscribed).
 */
export type UpdatePlan = 'replace' | 'none' | 'quiet'

export function planUpdate(showing: boolean, engine: Engine, others: boolean, visible: boolean): UpdatePlan {
  if (showing) return 'replace'
  switch (engine) {
    case 'chromium':
    case 'firefox-android':
      return 'none'
    case 'firefox':
      return others || visible ? 'none' : 'quiet'
  }
  return 'quiet'
}

/**
 * What to do with an update of tag on this device, from what is showing:
 * a notification with its tag, other notifications of Skirl, a window in
 * view. Where the worker cannot list notifications it replaces.
 */
export async function updatePlan(tag: string, env: Env): Promise<UpdatePlan> {
  const reg = env.registration
  if (typeof reg?.getNotifications !== 'function') return 'replace'
  let shown: readonly Shown[]
  try {
    shown = await reg.getNotifications()
  } catch {
    return 'replace'
  }
  const showing = shown.some((n) => safely(() => n.tag) === tag)
  if (showing) return 'replace'
  const visible = await windows(env).then(
    (ws) => ws.some((w) => w.visibilityState === 'visible'),
    () => false,
  )
  return planUpdate(false, engineOf(safely(() => env.navigator?.userAgent) ?? ''), shown.length > 0, visible)
}

/**
 * The receipt token of a notification of a group, as the worker showed it
 * ({receipt, group}) or a browser made it from a declarative push ({skirl:
 * {receipt, group}}); "" for any other.
 */
export function groupToken(data: unknown): string {
  const d = obj(data)
  if (!d) return ''
  const s = obj(d.skirl)
  for (const part of [d, s]) {
    if (!part || !readGroup(part.group)) continue
    const r = part.receipt
    if (typeof r === 'string' && TOKEN.test(r)) return r
  }
  return ''
}

/** A notification the person closed (or tapped): if it is a group's, the server hears. Never rejects. */
export async function onClose(n: { readonly data: unknown }, env: Env): Promise<void> {
  const token = groupToken(safely(() => n.data))
  if (!token) return
  try {
    await sendClosed(env, token)
  } catch {
    /* the next update finds it gone and says so (updatePlan) */
  }
}
