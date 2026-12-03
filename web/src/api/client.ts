// SPDX-License-Identifier: AGPL-3.0-only

// The one fetch wrapper: same origin, the session cookie, JSON both ways.
// A 401 anywhere (except where a caller expects one, such as signing in)
// hands over to the unauthorized handler, which goes to /login and
// remembers where the user was. Every request says how the app runs
// (X-Skirl-Display): the server reads it when a session is made, so a
// session made in the installed app stays signed in (docs/specs/SEC2.md).

import { displayMode } from '../session/display.ts'

/** 40140: the session is locked; the password brings it back (session/lock.ts). */
export const LOCKED = 40140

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

export async function api<T>(path: string, opts: RequestOptions = {}): Promise<T> {
  const headers: Record<string, string> = { Accept: 'application/json', 'X-Skirl-Display': displayMode(), ...opts.headers }
  const init: RequestInit = { method: opts.method ?? 'GET', credentials: 'same-origin', headers, signal: opts.signal }
  if (opts.body instanceof FormData) {
    init.body = opts.body // multipart: the browser sets the type and boundary
  } else if (opts.body !== undefined) {
    headers['Content-Type'] = 'application/json'
    init.body = JSON.stringify(opts.body)
  }
  const res = await send(`/api/v1${path}`, init)
  if (!res.ok) {
    const err = await toError(res)
    if (res.status === 401 && !opts.allow401) onUnauthorized(err)
    throw err
  }
  if (res.status === 204) return undefined as T
  return (await res.json()) as T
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
