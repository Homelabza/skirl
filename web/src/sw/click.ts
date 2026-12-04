// SPDX-License-Identifier: AGPL-3.0-only

// A notification clicked, and the http actions the worker runs (for a
// notification's button and for a page's): docs/specs/M4.md, section 6;
// docs/specs/M6b.md, section 5. The worker's globals are handed in
// (env.ts). A click that fails is reported with the receipt token the
// notification carries (report.ts). An http action is sent only once the
// reader agreed to its method and address (SEC2, XSS2): a notification's
// button that is not allowed on this device opens the message in the app,
// which asks.

import { type Env, safely, windows } from './env.ts'
import {
  type Ask,
  askOf,
  type Asked,
  type Confirm,
  confirms,
  type Failure,
  failureText,
  type HttpAction,
  isAllowed,
  plan,
  readAllowances,
  RUN_TIMEOUT_MS,
  type RunResult,
  withAllowance,
} from './actions.ts'
import { onClose } from './group.ts'
import { ICON, BADGE } from './handle.ts'
import { reporter } from './report.ts'

const TOKEN = /^[A-Za-z0-9_-]{22}$/

/** A notification, as a click hands it over. */
export type Clicked = { readonly tag: string; readonly data: unknown; close(): void }

type ClickData = {
  id?: unknown
  url?: unknown
  receipt?: unknown
  actions?: { action: string; label?: string; url?: string; run?: string }[]
  /** A notification the browser made from a declarative push carries Skirl's part here. */
  skirl?: { id?: unknown; receipt?: unknown }
}

/** Handles a click on n (action: the button's, "" for the notification itself). Never rejects. */
export async function onClick(n: Clicked, action: string, env: Env): Promise<void> {
  const data = (safely(() => n.data) ?? {}) as ClickData
  const token = [data.receipt, data.skirl?.receipt].find((t): t is string => typeof t === 'string' && TOKEN.test(t)) ?? ''
  const report = reporter(env, token)
  try {
    n.close()
  } catch (err) {
    report.fail('click', err)
  }
  // Tapped is seen: a group's notification is closed for good (group.ts).
  const closed = onClose(n, env)
  try {
    await (action ? button(n, action, data, env) : open(data, env))
  } catch (err) {
    report.fail('click', err)
  }
  await Promise.all([report.settled(), closed])
}

/** The app's page for a message, asking about one of its http actions (routes/MessageLink.tsx). */
export function askPath(messageId: string, actionId: string): string {
  return `/m/${encodeURIComponent(messageId)}?action=${encodeURIComponent(actionId)}`
}

async function button(n: Clicked, action: string, data: ClickData, env: Env): Promise<void> {
  const target = Array.isArray(data.actions) ? data.actions.find((a) => a.action === action) : undefined
  if (target?.url && typeof env.clients?.openWindow === 'function') await env.clients.openWindow(target.url)
  if (target?.run && typeof data.id === 'string' && data.id) {
    const r = await run(env, data.id, target.run)
    // Not allowed on this device yet, or signed out: nothing was sent. The
    // worker cannot ask, so the app opens on the message and asks there
    // (after signing in, if it must).
    if (!r.ok && (r.reason === 'ask' || r.reason === 'signed-out')) {
      await open({ url: askPath(data.id, target.run) }, env)
      return
    }
    // A failure is said in a notification of its own; success is silent.
    if (!r.ok && env.registration) {
      await env.registration.showNotification(`${target.label ?? 'Action'} failed`, {
        body: r.text,
        tag: `${n.tag}-action`,
        icon: ICON,
        badge: BADGE,
      })
    }
  }
}

/** The notification itself: the app window goes to the message, or one opens. */
async function open(data: ClickData, env: Env): Promise<void> {
  const id = typeof data.id === 'string' ? data.id : typeof data.skirl?.id === 'string' ? data.skirl.id : ''
  const path = typeof data.url === 'string' ? data.url : id ? `/m/${encodeURIComponent(id)}` : '/inbox'
  const url = new URL(path, env.origin)
  if (url.origin !== env.origin) return
  // An app window: this origin, and a page of the app rather than a file
  // (the manifest, an image) someone opened in a tab.
  const app = (await windows(env)).find((w) => {
    const u = safely(() => new URL(w.url))
    return !!u && u.origin === env.origin && !(u.pathname.split('/').pop() ?? '').includes('.')
  })
  if (app) {
    // Tell it where to go first: focus is only allowed for a real click.
    app.postMessage({ type: 'skirl-navigate', path: url.pathname + url.search })
    if (typeof app.focus === 'function') await app.focus().catch(() => undefined)
    return
  }
  if (typeof env.clients?.openWindow === 'function') await env.clients.openWindow(url.href)
}

/** How a run was asked for: check (send nothing), or what the reader confirmed. */
export type RunOptions = { check?: boolean; confirm?: Confirm }

/**
 * Runs action actionId of message messageId, as the server stores it, if
 * the reader agreed: confirm matches what it would send now, or this
 * person allowed the message's topic to call that address on this device.
 * Otherwise nothing is sent and the answer is what to ask (reason "ask").
 */
export async function run(env: Env, messageId: string, actionId: string, opts: RunOptions = {}): Promise<RunResult> {
  const r = await attempt(env, messageId, actionId, opts)
  if (r.ok || r.reason === 'ask') return r
  return { ...r, text: failureText(r, env.origin) }
}

type Attempt = { ok: true; status: number; cleared: boolean } | { ok: false; reason: Failure; status?: number } | Asked

const asked = (ask: Ask, allowed: boolean): Asked => ({ ok: false, reason: 'ask', ask, allowed })

/** Who is signed in here (their id), or null when that cannot be told. */
async function whoAmI(env: Env): Promise<number | null> {
  try {
    const res = await env.fetch?.('/api/v1/auth/me', { credentials: 'same-origin' })
    if (!res?.ok) return null
    const id = ((await res.json()) as { id?: unknown }).id
    return Number.isInteger(id) ? (id as number) : null
  } catch {
    return null
  }
}

/** Whether the signed-in person allowed this topic to call this address on this device. */
async function allowedHere(env: Env, user: number | null, a: Ask): Promise<boolean> {
  if (user === null || !env.allowances) return false
  try {
    return isAllowed(readAllowances(await env.allowances.read()), user, a.topic, a.origin)
  } catch {
    return false
  }
}

/** Keeps "always allow" for this person, topic and address; a failure to keep it stops nothing. */
async function remember(env: Env, user: number | null, a: Ask): Promise<void> {
  if (user === null || !env.allowances) return
  try {
    const list = readAllowances(await env.allowances.read())
    await env.allowances.write({ v: 1, allowed: withAllowance(list, { user, topic: a.topic, origin: a.origin, at: Math.floor(Date.now() / 1000) }) })
  } catch {
    /* asked again next time */
  }
}

async function attempt(env: Env, messageId: string, actionId: string, opts: RunOptions): Promise<Attempt> {
  const f = env.fetch
  if (!f) return { ok: false, reason: 'network' }
  const own = `/api/v1/messages/${encodeURIComponent(messageId)}`
  const me = whoAmI(env)
  let a: HttpAction | undefined
  let topic = ''
  try {
    const res = await f(own, { credentials: 'same-origin', headers: { Accept: 'application/json' } })
    if (res.status === 401) return { ok: false, reason: 'signed-out' }
    if (!res.ok) return { ok: false, reason: 'gone' }
    const m = (await res.json()) as { topic?: unknown; actions?: HttpAction[] }
    a = m.actions?.find((x) => x.id === actionId && x.action === 'http')
    topic = typeof m.topic === 'string' ? m.topic : ''
  } catch {
    return { ok: false, reason: 'network' }
  }
  if (!a) return { ok: false, reason: 'gone' }
  const p = plan(a, env.protocol)
  if ('fail' in p) return { ok: false, reason: p.fail }
  // XSS2: the reader agrees to the method and the address before anything
  // leaves; what they agreed to must still be what would be sent.
  const ask = askOf(p, a.label, topic)
  const user = await me
  if (opts.check) return asked(ask, await allowedHere(env, user, ask))
  if (opts.confirm) {
    if (!confirms(opts.confirm, ask)) return asked(ask, false)
    if (opts.confirm.remember) await remember(env, user, ask)
  } else if (!(await allowedHere(env, user, ask))) {
    return asked(ask, false)
  }
  let status = 0
  try {
    // Without AbortSignal.timeout the browser's own limit applies.
    const signal = safely(() => env.timeout?.(RUN_TIMEOUT_MS))
    const res = await f(p.url, signal ? { ...p.init, signal } : p.init)
    if (res.type === 'opaqueredirect') return { ok: false, reason: 'redirect' }
    if (!res.ok) return { ok: false, reason: 'status', status: res.status }
    status = res.status
  } catch (err) {
    return { ok: false, reason: (err as { name?: unknown } | null)?.name === 'TimeoutError' ? 'timeout' : 'network' }
  }
  // clear=true: the message is read once the action succeeded.
  if (a.clear) await f(`${own}/read`, { method: 'POST', credentials: 'same-origin' }).catch(() => undefined)
  return { ok: true, status, cleared: !!a.clear }
}
