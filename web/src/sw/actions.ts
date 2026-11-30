// SPDX-License-Identifier: AGPL-3.0-only

// http actions, run by the reader's browser through the service worker
// (docs/specs/M6b.md, section 5). The page's policy keeps connect-src
// 'self'; the worker is served with connect-src https: http:. Pure, so it
// is tested without a worker. Only the worker imports it (the app imports
// its types only): code shared with the app would become a chunk sw.js
// imports, and a classic worker cannot import.
//
// SEC2, XSS2: the sender chooses the address, so no request leaves before
// the reader has seen its method and address and agreed, for this press,
// or for every button of this topic calling that address on this device
// (an allowance, kept in Cache Storage where the page and the worker both
// read it; web/src/lib/allowedActions.ts is the page's side).

/** An http action as the server stores it (ntfy's fields). */
export type HttpAction = {
  id?: string
  action: string
  label: string
  url?: string
  method?: string
  headers?: Record<string, unknown>
  body?: string
  clear?: boolean
}

export type Failure = 'mixed' | 'invalid' | 'network' | 'timeout' | 'status' | 'redirect' | 'gone' | 'signed-out'

/** What the reader is shown before a button's request is sent. */
export type Ask = {
  /** The button's label, as the sender wrote it. */
  label: string
  /** GET, POST, PUT… as it will be sent. */
  method: string
  /** Where it goes: scheme, host and port (https://door.example:8443). */
  origin: string
  /** The host alone, for the "always allow" line (door.example:8443). */
  host: string
  /** The message's topic: an allowance is for one topic and one address. */
  topic: string
}

/** What the reader agreed to on the page: sent only if the request is still this. */
export type Confirm = { method: string; origin: string; remember?: boolean }

/**
 * Nothing was sent: the reader must agree first (allowed false), or, for a
 * check, would not need to (allowed true).
 */
export type Asked = { ok: false; reason: 'ask'; ask: Ask; allowed: boolean }

/** What running an action came to; a failure says what in text. */
export type RunResult = { ok: true; status: number; cleared: boolean } | { ok: false; reason: Failure; status?: number; text: string } | Asked

/** One "always allow": this person's buttons of this topic may call this address from this device. */
export type Allowance = { user: number; topic: string; origin: string; at: number }

/** Where the allowances are kept: the worker's config cache (sw.ts), as JSON. */
export const ALLOWED_CACHE = 'skirl-config'
export const ALLOWED_URL = '/__skirl/actions-allowed'
/** At most this many are kept; the oldest go first. */
export const MAX_ALLOWANCES = 200

/** How long the worker waits for the target to answer. */
export const RUN_TIMEOUT_MS = 15_000

/**
 * The request an action makes, or why it cannot be made. As in ntfy the
 * method defaults to POST. No cookies or referrer go with it. The
 * browser's CORS rules hide the answer from an address that does not allow
 * Skirl's, but a simple request (GET, or POST with a form or text body)
 * reaches it all the same: that is why the reader agrees first.
 */
export function plan(a: HttpAction, ownProtocol: string): { url: string; init: RequestInit } | { fail: Failure } {
  let u: URL
  try {
    u = new URL(a.url ?? '')
  } catch {
    return { fail: 'invalid' }
  }
  if ((u.protocol !== 'https:' && u.protocol !== 'http:') || !u.hostname) return { fail: 'invalid' }
  // Mixed content: a page or worker on HTTPS cannot call plain HTTP.
  if (ownProtocol === 'https:' && u.protocol === 'http:') return { fail: 'mixed' }
  const method = (a.method || 'POST').toUpperCase()
  const headers: Record<string, string> = {}
  for (const [k, v] of Object.entries(a.headers ?? {})) if (typeof v === 'string') headers[k] = v
  return {
    url: u.href,
    init: {
      method,
      headers,
      body: method === 'GET' || method === 'HEAD' ? undefined : (a.body ?? ''),
      mode: 'cors',
      credentials: 'omit',
      referrerPolicy: 'no-referrer',
      cache: 'no-store',
      // A redirect is not followed: it would take the request to an
      // address the reader never saw (and a 307 keeps its method and body).
      redirect: 'manual',
    },
  }
}

/** The method and address the reader agrees to, from a plan. */
export function askOf(p: { url: string; init: RequestInit }, label: string, topic: string): Ask {
  const u = new URL(p.url)
  return { label, method: String(p.init.method ?? 'POST'), origin: u.origin, host: u.host, topic }
}

/** Whether what the page confirmed is still what would be sent. */
export function confirms(c: Confirm | undefined, a: Ask): boolean {
  return !!c && c.method === a.method && c.origin === a.origin
}

/** The allowances stored (a JSON document), the malformed ones left out. */
export function readAllowances(doc: unknown): Allowance[] {
  const list = (doc as { allowed?: unknown } | null)?.allowed
  if (!Array.isArray(list)) return []
  return list.filter(
    (a): a is Allowance =>
      typeof a === 'object' &&
      a !== null &&
      Number.isInteger((a as Allowance).user) &&
      typeof (a as Allowance).topic === 'string' &&
      typeof (a as Allowance).origin === 'string' &&
      typeof (a as Allowance).at === 'number',
  )
}

const same = (a: Allowance, user: number, topic: string, origin: string) => a.user === user && a.topic.toLowerCase() === topic.toLowerCase() && a.origin === origin

/** Whether this person allowed this topic's buttons to call this address on this device. */
export function isAllowed(list: readonly Allowance[], user: number, topic: string, origin: string): boolean {
  return list.some((a) => same(a, user, topic, origin))
}

/** The list with one more allowance (or that one renewed), the oldest dropped past MAX_ALLOWANCES. */
export function withAllowance(list: readonly Allowance[], a: Allowance): Allowance[] {
  return [...list.filter((x) => !same(x, a.user, a.topic, a.origin)), a].slice(-MAX_ALLOWANCES)
}

/** The failure in words, naming the browser's limits rather than a bare "failed". */
export function failureText(r: { reason: Failure; status?: number }, origin: string): string {
  switch (r.reason) {
    case 'mixed':
      return 'Not sent: a page on HTTPS cannot call a plain-HTTP address.'
    case 'invalid':
      return 'Not sent: the address is not an http or https URL.'
    case 'network':
      // The browser hides the answer of an address that does not allow
      // this server (CORS), but a plain request still reaches it.
      return `No answer this browser may read: the address cannot be reached from here, or does not allow requests from ${origin} (CORS). It may still have got the request.`
    case 'timeout':
      return `No answer within ${RUN_TIMEOUT_MS / 1000} seconds.`
    case 'status':
      return `Failed: the address answered ${r.status ?? 'with an error'}.`
    case 'redirect':
      return 'Not followed: the address redirected it elsewhere.'
    case 'gone':
      return 'This action is no longer available.'
    case 'signed-out':
      return 'Sign in again to run this action.'
  }
}

/**
 * The message the page sends the worker to run one of a message's
 * actions. check: only say what it would send and whether that is allowed
 * already; nothing is sent. confirm: what the reader agreed to.
 */
export type RunRequest = { type: 'skirl-run'; message: string; action: string; check?: boolean; confirm?: Confirm }

export function isRunRequest(d: unknown): d is RunRequest {
  const r = d as RunRequest | null
  return typeof r === 'object' && r !== null && r.type === 'skirl-run' && typeof r.message === 'string' && typeof r.action === 'string'
}

/** The confirmation a page sent, if it is well-formed. */
export function confirmOf(d: unknown): Confirm | undefined {
  const c = (d as { confirm?: unknown } | null)?.confirm as Confirm | null | undefined
  if (typeof c !== 'object' || c === null || typeof c.method !== 'string' || typeof c.origin !== 'string') return undefined
  return { method: c.method, origin: c.origin, remember: c.remember === true }
}
