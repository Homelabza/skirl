// SPDX-License-Identifier: AGPL-3.0-only

// What the worker's handlers use of the worker's globals, handed to them
// (docs/specs/T5.md, section 1). sw.ts makes it from the real ones; the
// tests make it from stand-ins, with any of them missing. Every member an
// engine may lack is optional here, so nothing uses one unchecked.
//
// Types of its own, not the WebWorker lib's: these modules are type-checked
// with the DOM lib too (tsconfig.app.json), which has no Clients.

/** A notification showing, as the handlers use one. */
export type Shown = { readonly tag: string; readonly data: unknown; close(): void }

export type Registration = {
  showNotification(title: string, options?: NotificationOptions): Promise<void>
  getNotifications?(): Promise<readonly Shown[]>
}

export type WindowLike = { readonly url: string; readonly visibilityState?: string; postMessage(message: unknown): void; focus?(): Promise<unknown> }

export type Clients = {
  matchAll?(options: { type: 'window'; includeUncontrolled: boolean }): Promise<readonly WindowLike[]>
  openWindow?(url: string): Promise<unknown>
}

export type Nav = {
  readonly userAgent?: string
  setAppBadge?(contents?: number): Promise<void>
  clearAppBadge?(): Promise<void>
}

/** fetch, called as a function (never as a method of something else). */
export type Fetch = (url: string, init: RequestInit) => Promise<Response>

/** What the receipt and the failure beacon need. */
export type Net = {
  fetch: Fetch | undefined
  /** Whether Request has keepalive: only then is it asked for. */
  keepalive: boolean
  /** This worker's build (__SKIRL_BUILD__). */
  build: string
}

/**
 * The http actions' allowances (actions.ts), one JSON document in Cache
 * Storage, which the page reads and edits too. read gives null when there
 * is none.
 */
export type AllowStore = { read(): Promise<unknown>; write(doc: unknown): Promise<void> }

export type Env = Net & {
  /** This server, e.g. https://notify.example.com. */
  origin: string
  /** Its scheme, https: or http:. */
  protocol: string
  registration: Registration | undefined
  /** The Notification interface, for maxActions; undefined where the worker has none. */
  Notification: unknown
  navigator: Nav | undefined
  clients: Clients | undefined
  /** Where the allowances are kept; undefined without Cache Storage (then every press asks). */
  allowances: AllowStore | undefined
  /** AbortSignal.timeout, where there is one. */
  timeout: ((ms: number) => AbortSignal) | undefined
  /** Resolves after ms (setTimeout); the tests shorten it. */
  wait(ms: number): Promise<void>
}

/** The value fn returns, or undefined when it throws. */
export function safely<T>(fn: () => T): T | undefined {
  try {
    return fn()
  } catch {
    return undefined
  }
}

/** The windows of this app, or [] where the worker cannot list them. */
export async function windows(env: Env): Promise<readonly WindowLike[]> {
  const c = env.clients
  if (typeof c?.matchAll !== 'function') return []
  return c.matchAll({ type: 'window', includeUncontrolled: true })
}
