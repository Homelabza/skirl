// SPDX-License-Identifier: AGPL-3.0-only

// Reading a push in the service worker. Pure, so it can be tested without
// a worker. The worker bundle imports nothing from the app (it must be one
// file), so the link allow-list below repeats web/src/lib/links.ts.

import { type Group, readGroup } from './group.ts'
import { readWithdrawn, type Withdrawn } from './withdraw.ts'

/** What the worker shows for one push. */
export type PushView = {
  title: string
  body: string
  tag: string
  /** Where a click goes: a same-origin URL. */
  url: string
  /** The message id, or "" for a test notification. */
  id: string
  /** Receipt token, or "" when the push carries no valid one. */
  receipt: string
  /** The user's unread total, for the app badge; null when absent. */
  unread: number | null
  /** Notification buttons: a URL to open (view), or an http action's id to run. */
  actions: ({ label: string; url: string; run?: undefined } | { label: string; run: string; url?: undefined })[]
  /** An attached picture on this server (/file/...), or "". */
  image: string
  /** The message's time (Unix seconds), 0 when absent. */
  time: number
  /** Sequences deleted or cleared lately: their notifications close as this one shows. */
  withdrawn: Withdrawn[]
  /** The repeats group of the message, null for none: an update replaces its notification quietly (group.ts). */
  group: Group | null
}

const SCHEMES = new Set(['http:', 'https:', 'mailto:', 'tel:', 'geo:'])
const TOKEN = /^[A-Za-z0-9_-]{22}$/
const MAX_ACTIONS = 2

/** v when it is text, at most max UTF-16 units and never half an emoji; else "". */
function str(v: unknown, max = 4096): string {
  if (typeof v !== 'string') return ''
  return v.length <= max ? v : cut(v, max)
}

/** Text to show, as str, but a cut ends with "…" (docs/specs/T3.md, D12). */
function text(v: unknown, max = 4096): string {
  if (typeof v !== 'string') return ''
  return v.length <= max ? v : `${cut(v, max - 1)}…`
}

/** v's first max UTF-16 units, one fewer when the last would be half a character. */
function cut(v: string, max: number): string {
  const last = v.charCodeAt(max - 1)
  return v.slice(0, last >= 0xd800 && last <= 0xdbff ? max - 1 : max)
}

function allowed(raw: string): string | null {
  try {
    const u = new URL(raw)
    if (!SCHEMES.has(u.protocol)) return null
    if ((u.protocol === 'http:' || u.protocol === 'https:') && !u.hostname) return null
    return u.href
  } catch {
    return null
  }
}

type Fields = Record<string, unknown>

function obj(v: unknown): Fields | null {
  return typeof v === 'object' && v !== null && !Array.isArray(v) ? (v as Fields) : null
}

/** notification.data.skirl, if it is Skirl's (it has v). */
function skirlOf(n: Fields): Fields | null {
  const s = obj(obj(n.data)?.skirl)
  return s && typeof s.v === 'number' ? s : null
}

/**
 * One view from a notification (the JSON member, or the Notification a
 * browser made from it) and Skirl's part of it, if there is one.
 */
function view(n: Fields, skirl: Fields | null, origin: string): PushView {
  const s = skirl ?? {}
  const id = str(s.id, 64)
  // Clicks stay on this server: navigate is used only if it is same-origin.
  let url = id ? `${origin}/m/${encodeURIComponent(id)}` : `${origin}/inbox`
  const nav = str(n.navigate)
  if (nav) {
    try {
      const u = new URL(nav, origin)
      if (u.origin === origin) url = u.href
    } catch {
      /* keep the default */
    }
  }
  const actions: PushView['actions'] = []
  if (Array.isArray(s.actions)) {
    for (const a of s.actions as unknown[]) {
      if (typeof a !== 'object' || a === null) continue
      const label = text((a as { label?: unknown }).label, 128)
      const run = str((a as { run?: unknown }).run, 64)
      const href = allowed(str((a as { url?: unknown }).url))
      if (label && run && /^[A-Za-z0-9_-]+$/.test(run)) actions.push({ label, run })
      else if (label && href) actions.push({ label, url: href })
      if (actions.length === MAX_ACTIONS) break
    }
  }
  // A picture only from this server's /file/: a push never makes the
  // device fetch from anywhere else.
  let image = ''
  try {
    const u = new URL(str(n.image), origin)
    if (u.origin === origin && u.pathname.startsWith('/file/')) image = u.href
  } catch {
    /* none */
  }
  const receipt = str(s.receipt, 64)
  const unread = typeof s.unread === 'number' && Number.isFinite(s.unread) && s.unread >= 0 ? Math.floor(s.unread) : null
  const time = typeof s.time === 'number' && Number.isFinite(s.time) ? s.time : 0
  return {
    title: text(n.title, 1024) || text(s.topic, 64) || 'Skirl',
    body: text(n.body),
    tag: str(n.tag, 128) || id,
    url,
    id,
    receipt: TOKEN.test(receipt) ? receipt : '',
    unread,
    actions,
    image,
    time,
    withdrawn: readWithdrawn(s.withdrawn),
    group: readGroup(s.group),
  }
}

/**
 * Parses a push payload (event.data): Skirl's part is in
 * notification.data.skirl. Anything that is not Skirl's (no skirl.v there)
 * is null.
 */
export function parsePush(text: string | null | undefined, origin: string): PushView | null {
  if (!text) return null
  let doc: unknown
  try {
    doc = JSON.parse(text)
  } catch {
    return null
  }
  const n = obj(obj(doc)?.notification)
  const s = n && skirlOf(n)
  return n && s ? view(n, s, origin) : null
}

/**
 * Reads a declarative push the browser parsed itself. When the push is
 * mutable, the worker gets the Notification it made (event.notification)
 * and no data (Push API, section 10.3). Skirl's part rides in its data.
 * Without that part, the notification's own title, body and link are
 * read, never less than the browser would have shown by itself. Null
 * when there is no notification with a title. The worker leaves a
 * declared notification to the browser to show (sw/handle.ts); a classic
 * push that parses to nothing gets a generic one.
 */
export function parseDeclared(notification: unknown, origin: string): PushView | null {
  const n = obj(notification)
  if (!n) return null
  const s = skirlOf(n)
  if (s) return view(n, s, origin)
  return str(n.title, 1024) ? view(n, null, origin) : null
}

/**
 * The receipt token alone, read before anything else is (docs/specs/T5.md,
 * section 1): from the payload, or from the notification a browser made
 * of a declarative push. "" when there is none or it is not well-formed.
 * Never throws, whatever the push or the notification's getters do.
 */
export function receiptOf(text: string | null | undefined, notification: unknown): string {
  const token = (n: Fields | null) => {
    const r = n ? skirlOf(n)?.receipt : undefined
    return typeof r === 'string' && TOKEN.test(r) ? r : ''
  }
  let found = ''
  if (text) {
    try {
      found = token(obj(obj(JSON.parse(text))?.notification))
    } catch {
      /* not JSON: the notification may have it */
    }
  }
  if (!found) {
    try {
      found = token(obj(notification))
    } catch {
      /* a getter that throws: no token */
    }
  }
  return found
}
