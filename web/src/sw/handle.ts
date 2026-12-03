// SPDX-License-Identifier: AGPL-3.0-only

// The push handler (docs/specs/M4.md, section 6; docs/specs/T5.md, section
// 1), with the worker's globals handed to it (env.ts) so it is tested
// without a worker. Built so that no one fault loses a receipt:
//
// - The receipt is sent first, as soon as the push's token is read, and
//   nothing waits on it or for it.
// - A declarative push (event.notification set: iOS and iPadOS 18.4 and
//   later, Safari 18.5 and later on a Mac) is shown by the browser itself
//   once the event is over (even when the handler fails), so arrival is
//   display. Nothing is shown here: WebKit rejects showNotification in
//   that event unless it has a navigate URL (ServiceWorkerRegistration.cpp,
//   T5 research), and replacing what it shows gains nothing.
// - A classic push (event.data) always gets a notification: with
//   everything, else plainly, else its title alone. A push that shows
//   nothing costs the site (Chromium's budget, Safari's strikes). An
//   update of a repeats group replaces the group's notification in place,
//   without a sound or a banner where the browser can (group.ts); one
//   whose notification the person closed tells the server, and shows
//   nothing only where that costs nothing or next to nothing.

// - Every step catches its own failure and reports it (report.ts); none
//   stops another, and the promise this returns never rejects.

import { type Env, type Registration, safely, windows } from './env.ts'
import { updatePlan } from './group.ts'
import { parseDeclared, parsePush, type PushView, receiptOf } from './payload.ts'
import { type Reporter, reporter, sendClosed, sendReceipt } from './report.ts'
import { closedBy, engineOf, noteOf, parseWithdrawal, planWithdrawal, type Withdrawn, withdrawnLine } from './withdraw.ts'

export const ICON = '/icons/icon-192.png'
export const BADGE = '/icons/badge-96.png'
/** How long a classic push waits for the badge before it is done without it. */
export const BADGE_WAIT_MS = 1000
/**
 * How long a declarative push waits for its receipt and reports. The
 * browser shows the declared notification only once the event is over,
 * so a request that hangs must not hold it back; keepalive lets it finish
 * after, where the engine has it.
 */
export const DECLARED_WAIT_MS = 4000

/** A push event as the handler reads it. */
export type PushInput = { readonly data?: { text(): string } | null; readonly notification?: unknown }

/** Handles one push; resolves when everything it started is done. Never rejects. */
export async function onPush(event: PushInput, env: Env): Promise<void> {
  try {
    await handle(event, env)
  } catch {
    /* every step catches its own failure; this is only the last guard */
  }
}

async function handle(event: PushInput, env: Env): Promise<void> {
  const declared = safely(() => event.notification) ?? null
  let text: string | null = null
  let unread: unknown = null
  try {
    text = event.data ? event.data.text() : null
  } catch (err) {
    unread = err
  }
  const gone = safely(() => parseWithdrawal(text))
  if (gone) return withdraw(gone, env)

  // 1. The receipt, on its own.
  const token = receiptOf(text, declared)
  const report = reporter(env, token)
  const receipt = sendReceipt(env, token, report)

  // 2. What the push says.
  if (unread !== null) report.fail('parse', unread)
  let p: PushView | null = null
  try {
    p = parsePush(text, env.origin) ?? parseDeclared(declared, env.origin)
  } catch (err) {
    report.fail('parse', err)
  }
  if (p) report.hide(p.title, p.body)

  // 3. The notification, the badge, and the notifications it withdraws.
  const rest = declared !== null ? whenDeclared(p, env, report) : classic(p, token, env, report)
  const done = Promise.all([receipt, rest]).then(() => report.settled())
  await (declared !== null ? Promise.race([done, env.wait(DECLARED_WAIT_MS)]) : done)
}

/**
 * A declarative push: the browser shows the notification it was sent when
 * the event is over, so only what must finish is waited on: the receipt
 * (a round trip: the worker stays alive for it) and closing old
 * notifications. The badge is set and not waited on: in this event
 * WebKit records it and never settles the promise (T5 research), and a
 * timer would only hold the notification back.
 */
async function whenDeclared(p: PushView | null, env: Env, report: Reporter): Promise<void> {
  if (!p) return
  void badge(p, env, report)
  await closeWithdrawn(p, env, report)
}

/** A classic push: a notification, always; the badge for at most a second; then the withdrawn ones closed. */
async function classic(p: PushView | null, token: string, env: Env, report: Reporter): Promise<void> {
  const badged = p ? Promise.race([badge(p, env, report), env.wait(BADGE_WAIT_MS)]) : undefined
  await show(p, token, env, report)
  await Promise.all([badged, p && closeWithdrawn(p, env, report)])
}

type Attempt = [title: string, options: NotificationOptions | undefined]

/** Shows the first of attempts that can be shown: its index and the errors before it (-1 if none could). */
async function first(reg: Registration | undefined, attempts: Attempt[]): Promise<{ index: number; errors: unknown[] }> {
  const errors: unknown[] = []
  for (const [i, [title, options]] of attempts.entries()) {
    try {
      if (!reg || typeof reg.showNotification !== 'function') throw new TypeError('showNotification is not available')
      await reg.showNotification(title, options)
      return { index: i, errors }
    } catch (err) {
      errors.push(err)
    }
  }
  return { index: -1, errors }
}

/** Notification.maxActions where the worker has it, else 0 (Safari has none: no buttons). */
function maxActions(N: unknown): number {
  if ((typeof N !== 'function' && typeof N !== 'object') || N === null || !('maxActions' in N)) return 0
  const m = Number((N as { maxActions: unknown }).maxActions)
  return Number.isFinite(m) && m > 0 ? Math.floor(m) : 0
}

async function show(p: PushView | null, token: string, env: Env, report: Reporter): Promise<void> {
  const reg = env.registration
  if (!p) {
    const r = await first(reg, [
      ['New notification', { icon: ICON, badge: BADGE, data: { receipt: token } }],
      ['New notification', undefined],
    ])
    if (r.errors.length > 0) report.fail('show', r.errors[0])
    return
  }
  const update = p.group?.update === true && p.tag !== ''
  if (update) {
    const plan = await updatePlan(p.tag, env)
    // Closed by the person: the server stops the group's updates here.
    if (plan !== 'replace') await sendClosed(env, token).catch(() => undefined)
    if (plan === 'none') return
  }
  let actions: PushView['actions'] = []
  try {
    actions = p.actions.slice(0, maxActions(env.Notification))
  } catch (err) {
    report.fail('actions', err)
  }
  // The receipt token rides along for the click's beacon (click.ts), and
  // for the close report of a group's notification (group.ts).
  const data = {
    id: p.id,
    url: p.url,
    time: p.time,
    receipt: token,
    actions: actions.map((a, i) => ({ action: `a${i}`, label: a.label, url: a.url, run: a.run })),
    ...(p.group ? { group: p.group } : {}),
  }
  // An update: in place, no banner (renotify, Chromium; it needs a tag),
  // no sound (silent: Chromium, Firefox 132 and later). renotify is not in
  // every TypeScript lib.
  const quiet = update ? ({ silent: true, renotify: false } as object) : {}
  const full = {
    ...quiet,
    body: p.body,
    tag: p.tag,
    icon: ICON,
    badge: BADGE,
    ...(p.image ? ({ image: p.image } as object) : {}),
    data,
    // actions is in the Notifications spec but not in every TypeScript lib.
    ...(actions.length > 0 ? ({ actions: actions.map((a, i) => ({ action: `a${i}`, title: a.label })) } as object) : {}),
  }
  const r = await first(reg, [
    [p.title, full],
    [p.title, { ...quiet, body: p.body, tag: p.tag, data }],
    [p.title, undefined],
  ])
  if (r.errors.length === 0) return
  // Shown plainly: what was left out failed, the buttons if there were
  // any, else the pictures (the image, the icon and badge); the error is
  // the first try's. Not at all, or only its title: show, with the error
  // of the plain try.
  if (r.index === 1) report.fail(actions.length > 0 ? 'actions' : 'image', r.errors[0])
  else report.fail('show', r.errors[1])
}

/** Sets the app badge to the unread count, where the worker can. */
async function badge(p: PushView, env: Env, report: Reporter): Promise<void> {
  if (p.unread === null) return
  const nav = env.navigator
  try {
    if (p.unread > 0) {
      if (typeof nav?.setAppBadge === 'function') await nav.setAppBadge(p.unread)
    } else if (typeof nav?.clearAppBadge === 'function') await nav.clearAppBadge()
    else if (typeof nav?.setAppBadge === 'function') await nav.setAppBadge(0)
  } catch (err) {
    report.fail('badge', err)
  }
}

/** Closes, once the new one shows, the notifications of what the push names as gone. */
async function closeWithdrawn(p: PushView, env: Env, report: Reporter): Promise<void> {
  if (p.withdrawn.length === 0) return
  try {
    const reg = env.registration
    if (typeof reg?.getNotifications !== 'function') return
    const shown = await reg.getNotifications()
    for (const i of closedBy(shown.map((n) => noteOf(n.tag, n.data)), p.withdrawn, p.tag)) {
      try {
        shown[i]?.close()
      } catch (err) {
        report.fail('withdrawn', err)
      }
    }
  } catch (err) {
    report.fail('withdrawn', err)
  }
}

/**
 * A withdrawal: closes the notifications of a deleted or cleared message,
 * or keeps the last one in place with one line (planWithdrawal says
 * which). Shows nothing new, and leaves the badge as it is. It has no
 * receipt token, so a failure here is not reported.
 */
async function withdraw(list: Withdrawn[], env: Env): Promise<void> {
  try {
    const reg = env.registration
    if (typeof reg?.getNotifications !== 'function') return
    const shown = await reg.getNotifications()
    // Not knowing whether a window is in view, the last one is replaced
    // rather than closed: that never leaves the push showing nothing.
    const visible = await windows(env).then(
      (ws) => ws.some((w) => w.visibilityState === 'visible'),
      () => false,
    )
    const notes = shown.map((n) => noteOf(n.tag, n.data))
    const todo = planWithdrawal(notes, list, engineOf(safely(() => env.navigator?.userAgent) ?? ''), visible)
    for (const i of todo.close) safely(() => shown[i]?.close())
    const old = todo.replace && shown[todo.replace.index]
    if (!todo.replace || !old) return
    const data = (old.data ?? {}) as { id?: unknown; url?: unknown }
    // The same tag replaces it in place. renotify false (Chromium): no
    // banner or vibration; silent: no sound (Firefox, which has no
    // renotify, too).
    await reg.showNotification(withdrawnLine(todo.replace.why), {
      tag: old.tag,
      icon: ICON,
      badge: BADGE,
      silent: true,
      ...({ renotify: false } as object),
      data: {
        id: typeof data.id === 'string' ? data.id : '',
        url: todo.replace.why === 'cleared' && typeof data.url === 'string' ? data.url : '/inbox',
        time: notes[todo.replace.index]?.time ?? 0,
        withdrawn: true,
      },
    })
  } catch {
    /* nothing to report it with */
  }
}
