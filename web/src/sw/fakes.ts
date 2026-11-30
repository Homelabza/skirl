// SPDX-License-Identifier: AGPL-3.0-only

// Stand-ins for the worker's globals, for the handlers' tests (handle.test.ts,
// click.test.ts). Each records what was asked of it, in one log, in order.

import type { Env, Shown, WindowLike } from './env.ts'

export const origin = 'https://notify.example.com'
export const TOKEN = 'AAAAAAAAAAAAAAAAAAAAAA'
export const BUILD = 'mihz3k2a'

export type Posted = { url: string; init: RequestInit; body: Record<string, unknown> | null }

/** What WebKit says when a declarative push's handler shows a notification without navigate. */
export const WEBKIT_REFUSAL =
  'Call to showNotification() while handling a `push` event did not include NotificationOptions that specify a valid defaultAction url'

/** showNotification as WebKit has it while a declarative push is handled: refused without a valid navigate URL. */
export function webkitShow(log: string[]) {
  return async (title: string, options?: NotificationOptions) => {
    log.push(`show ${title}`)
    const nav = (options as { navigate?: unknown } | undefined)?.navigate
    try {
      new URL(String(nav))
    } catch {
      throw new TypeError(WEBKIT_REFUSAL)
    }
  }
}

/** A promise that never settles, as WebKit's setAppBadge in a declarative push (T5 research). */
export const never = () => new Promise<never>(() => undefined)

export function fake(notes: Shown[] = []) {
  const log: string[] = []
  const posted: Posted[] = []
  const shown: { title: string; options?: NotificationOptions }[] = []
  const badges: number[] = []
  const opened: string[] = []
  /** The allowances' document, as Cache Storage would hold it (null: none yet). */
  const allowed: { doc: unknown } = { doc: null }
  const env: Env = {
    origin,
    protocol: 'https:',
    build: BUILD,
    keepalive: true,
    fetch: async (url, init) => {
      log.push(`fetch ${url}`)
      posted.push({ url, init, body: typeof init.body === 'string' ? (JSON.parse(init.body) as Record<string, unknown>) : null })
      return new Response(null, { status: 204 })
    },
    registration: {
      showNotification: async (title, options) => {
        log.push(`show ${title}`)
        shown.push({ title, options })
      },
      getNotifications: async () => notes,
    },
    Notification: { maxActions: 2 },
    navigator: {
      userAgent: 'Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36',
      setAppBadge: async (n) => {
        log.push(`badge ${n}`)
        badges.push(n ?? 0)
      },
      clearAppBadge: async () => {
        log.push('badge cleared')
        badges.push(0)
      },
    },
    clients: {
      matchAll: async () => [] as WindowLike[],
      openWindow: async (url) => {
        opened.push(url)
        return null
      },
    },
    allowances: {
      read: async () => structuredClone(allowed.doc),
      write: async (doc) => {
        allowed.doc = structuredClone(doc)
      },
    },
    timeout: (ms) => AbortSignal.timeout(ms),
    wait: (ms) => new Promise((resolve) => setTimeout(resolve, ms / 50)),
  }
  /** The receipts posted, and the beacons, by step. */
  const receipts = () => posted.filter((p) => p.url === `/api/v1/receipts/${TOKEN}`)
  const beacons = () => posted.filter((p) => p.url === `/api/v1/receipts/${TOKEN}/failure`).map((p) => p.body)
  return { env, log, posted, shown, badges, opened, allowed, receipts, beacons }
}

/** A notification showing, as getNotifications lists one. */
export function note(tag: string, data: unknown, closed: string[]): Shown {
  return { tag, data, close: () => closed.push(tag) }
}

/** A Notification as WebKit hands it over: its fields are getters on its prototype. */
export class DeclaredNotification {
  #f: Record<string, unknown>
  constructor(f: Record<string, unknown>) {
    this.#f = f
  }
  get title() {
    return this.#f.title
  }
  get body() {
    if (this.#f.bodyThrows) throw new TypeError('body is not readable')
    return this.#f.body
  }
  get tag() {
    return this.#f.tag
  }
  get navigate() {
    return this.#f.navigate
  }
  get data() {
    return this.#f.data
  }
}

/** The notification member of a push as internal/push builds it. */
export function notification(over: Record<string, unknown> = {}, skirl: Record<string, unknown> = {}) {
  return {
    title: 'Mail server down',
    body: 'SMTP port 25 not responding',
    navigate: `${origin}/m/abcdefghijkl`,
    tag: 't3:abcdefghijkl',
    silent: false,
    mutable: true,
    data: { skirl: { v: 1, id: 'abcdefghijkl', topic: 'alerts', priority: 5, time: 1795600000, receipt: TOKEN, unread: 3, ...skirl } },
    ...over,
  }
}

/** A classic push event: the payload as data. */
export function classicPush(over: Record<string, unknown> = {}, skirl: Record<string, unknown> = {}) {
  const text = JSON.stringify({ web_push: 8030, mutable: true, notification: notification(over, skirl) })
  return { data: { text: () => text } }
}

/** A mutable declarative push as WebKit fires it: data null, the Notification it made. */
export function declaredPush(over: Record<string, unknown> = {}, skirl: Record<string, unknown> = {}) {
  return { data: null, notification: new DeclaredNotification(notification(over, skirl)) }
}
