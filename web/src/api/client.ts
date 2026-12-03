// SPDX-License-Identifier: AGPL-3.0-only

// The one fetch wrapper: same origin, the session cookie, JSON both ways.
// A 401 anywhere (except where a caller expects one, such as signing in)
// hands over to the unauthorized handler, which goes to /login and
// remembers where the user was. Every request says how the app runs
// (X-Skirl-Display): the server reads it when a session is made, so a
// session made in the installed app stays signed in (docs/specs/SEC2.md).
//
// The request allowance (docs/specs/RC6.md, section 2). The server counts
// one person's requests together, from every tab and device, and refuses
// the rest with 429 (42901) and Retry-After once they are used up. A 429
// is never asked again at once: it closes this tab's gate until
// Retry-After. Meanwhile every request waits for the gate, and when it
// opens they go in the order they came, a refused one back in its place;
// whoever asked (a page, Try again, a Save) only waits longer, and never
// sees the 429. The app's own refetching (api/spacing.ts) fires nothing
// while the gate is closed, and goes after the waiting requests when it
// opens. Each tab has a gate of its own: another tab of the same person
// meets its own first 429.

import { displayMode } from '../session/display.ts'

/** 40140: the session is locked; the password brings it back (session/lock.ts). */
export const LOCKED = 40140

/** 42901: the person's request allowance is used up for now. */
export const LIMITED = 42901

/** The longest Retry-After (s) the gate waits out; a longer one is the caller's to show. */
export const GATE_MAX = 60

export class ApiError extends Error {
  readonly status: number
  /** Skirl's error code (40101, 42909, ...), 0 when the body had none. */
  readonly code: number
  /** Seconds from Retry-After, on a 429. */
  readonly retryAfter: number | null
  /** For a locked session (40140): whose it is. */
  readonly lockedBy?: { username: string; display_name: string }

  constructor(status: number, code: number, message: string, retryAfter: number | null, lockedBy?: { username: string; display_name: string }) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
    this.retryAfter = retryAfter
    this.lockedBy = lockedBy
  }
}

let onUnauthorized: (err: ApiError) => void = () => {}

export function setUnauthorizedHandler(fn: (err: ApiError) => void): void {
  onUnauthorized = fn
}

export type RequestOptions = {
  method?: 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE'
  body?: unknown
  signal?: AbortSignal
  /** Do not redirect on 401: the caller handles it (sign-in, the session check). */
  allow401?: boolean
  headers?: Record<string, string>
}

/** How a request goes out: fetch, or the burst model's server (api/burst.test.ts). */
let send: (input: string, init: RequestInit) => Promise<Response> = (input, init) => fetch(input, init)

/** For tests: where this module's requests go. */
export function sendWith(fn: (input: string, init: RequestInit) => Promise<Response>): void {
  send = fn
}

// The gate.

type Waiter = { n: number; go: () => void }

/** When the gate opens again (ms since the epoch); 0: open. */
let closedUntil = 0
let reopen: ReturnType<typeof setTimeout> | undefined
/** The requests waiting, in the order they came. */
let waiting: Waiter[] = []
/** What goes once they have gone (the spacing's refetches). */
let after: (() => void)[] = []
const watchers = new Set<() => void>()
let asked = 0

/** When the gate opens again (ms since the epoch), 0 while it is open. */
export function limitedUntil(): number {
  return closedUntil
}

/** Calls fn whenever the gate closes or opens; returns the remove function. */
export function watchLimit(fn: () => void): () => void {
  watchers.add(fn)
  return () => watchers.delete(fn)
}

/** Runs fn now if the gate is open, else once it opens, after the requests that waited for it. */
export function whenOpen(fn: () => void): void {
  if (closedUntil === 0) fn()
  else after.push(fn)
}

/** The last 429 of the allowance (ms since the epoch), 0: none yet. */
let refusedAt = 0
let shortEnds: ReturnType<typeof setTimeout> | undefined

/** How long after a 429 the allowance counts as short (api/spacing.ts refetches slower meanwhile). */
export const SHORT_FOR = 60_000

/** Whether this tab met the allowance's 429 in the last SHORT_FOR. */
export function allowanceShort(now = Date.now()): boolean {
  return refusedAt !== 0 && now - refusedAt < SHORT_FOR
}

/** The gate as a page shows it (components/LimitNotice.tsx): changes only when watchLimit's watchers are told. */
export type Limit = { closed: boolean; seconds: number; short: boolean }

let shown: Limit = { closed: false, seconds: 0, short: false }

/** The gate now, as one value per change (for useSyncExternalStore). */
export function limitNow(): Limit {
  return shown
}

function tell(next: Partial<Limit>) {
  shown = { ...shown, ...next }
  for (const fn of watchers) fn()
}

function closeFor(seconds: number) {
  refusedAt = Date.now()
  clearTimeout(shortEnds)
  shortEnds = setTimeout(() => tell({ short: false }), SHORT_FOR)
  const until = Date.now() + Math.max(1, seconds) * 1000
  if (until <= closedUntil) return
  closedUntil = until
  clearTimeout(reopen)
  reopen = setTimeout(open, until - Date.now())
  tell({ closed: true, seconds: Math.max(1, seconds), short: true })
}

function open() {
  closedUntil = 0
  reopen = undefined
  const go = waiting
  waiting = []
  for (const w of go) w.go()
  // A turn later, so the requests released above are sent first.
  const next = after
  after = []
  if (next.length > 0) setTimeout(() => next.forEach(whenOpen), 0)
  tell({ closed: false })
}

/** Waits for the gate: request n's turn, in the order requests came. */
function turn(n: number, signal?: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    const onAbort = () => {
      waiting = waiting.filter((x) => x !== w)
      reject(signal?.reason ?? new DOMException('The operation was aborted.', 'AbortError'))
    }
    const w: Waiter = {
      n,
      go: () => {
        signal?.removeEventListener('abort', onAbort)
        resolve()
      },
    }
    if (signal?.aborted) return onAbort()
    const at = waiting.findIndex((x) => x.n > n)
    if (at < 0) waiting.push(w)
    else waiting.splice(at, 0, w)
    signal?.addEventListener('abort', onAbort, { once: true })
  })
}

export async function api<T>(path: string, opts: RequestOptions = {}): Promise<T> {
  const headers: Record<string, string> = { Accept: 'application/json', 'X-Skirl-Display': displayMode(), ...opts.headers }
  const init: RequestInit = { method: opts.method ?? 'GET', credentials: 'same-origin', headers, signal: opts.signal }
  if (opts.body instanceof FormData) {
    init.body = opts.body // multipart: the browser sets the type and boundary
  } else if (opts.body !== undefined) {
    headers['Content-Type'] = 'application/json'
    init.body = JSON.stringify(opts.body)
  }
  const n = ++asked
  for (;;) {
    if (closedUntil !== 0) await turn(n, opts.signal)
    const res = await send(`/api/v1${path}`, init)
    if (res.ok) {
      if (res.status === 204) return undefined as T
      return (await res.json()) as T
    }
    const err = await toError(res)
    // Refused before anything was done (the request limit is checked
    // first, internal/api/native.go): the same request again, in its turn.
    // A longer wait is not the allowance coming back (one request every
    // half second, or as an admin set it) but a limit of its own, such as
    // the names a topic's manager may try (access_names.go): its caller
    // says so.
    if (res.status === 429 && err.code === LIMITED && (err.retryAfter ?? 1) <= GATE_MAX) {
      closeFor(err.retryAfter ?? 1)
      continue
    }
    if (res.status === 401 && !opts.allow401) onUnauthorized(err)
    throw err
  }
}

async function toError(res: Response): Promise<ApiError> {
  let code = 0
  let message = res.statusText || `HTTP ${res.status}`
  let lockedBy: { username: string; display_name: string } | undefined
  try {
    const body: unknown = await res.json()
    if (typeof body === 'object' && body !== null) {
      const b = body as { code?: unknown; error?: unknown; username?: unknown; display_name?: unknown }
      if (typeof b.code === 'number') code = b.code
      if (typeof b.error === 'string') message = b.error
      if (code === LOCKED && typeof b.username === 'string') {
        lockedBy = { username: b.username, display_name: typeof b.display_name === 'string' ? b.display_name : '' }
      }
    }
  } catch {
    /* not JSON: keep the status text */
  }
  const ra = Number(res.headers.get('Retry-After'))
  return new ApiError(res.status, code, message, Number.isFinite(ra) && ra > 0 ? ra : null, lockedBy)
}

function hasControlOrBackslash(s: string): boolean {
  for (const ch of s) {
    const c = ch.charCodeAt(0)
    if (c < 0x20 || c === 0x7f || ch === '\\') return true
  }
  return false
}

/**
 * A path inside the app to return to after signing in, or /inbox. The value
 * comes from the URL, so it is resolved with the browser's URL parser (which
 * drops tabs and newlines and reads backslashes as slashes) and kept only if
 * it stays on this origin.
 */
export function safeNext(next: string | null, origin: string = window.location.origin): string {
  if (!next || !next.startsWith('/') || hasControlOrBackslash(next)) return '/inbox'
  let u: URL
  try {
    u = new URL(next, origin)
  } catch {
    return '/inbox'
  }
  if (u.origin !== origin || u.pathname.startsWith('/login')) return '/inbox'
  return u.pathname + u.search + u.hash
}
