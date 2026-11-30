// SPDX-License-Identifier: AGPL-3.0-only

// "Always allow" for http action buttons, on this device (SEC2, XSS2): the
// page's side of what the service worker keeps in Cache Storage. The
// worker adds one when the reader ticks "Always allow" and checks them
// before a button runs (src/sw/actions.ts, src/sw/click.ts); the page lists
// and removes them (Settings → Action buttons). The format is repeated
// here because the app may not import the worker's code (the worker must
// stay one file); allowedActions.test.ts checks that the two agree.

/** This person's buttons of this topic may call this address (scheme, host and port) from this device. */
export type Allowance = { user: number; topic: string; origin: string; at: number }

export const ALLOWED_CACHE = 'skirl-config'
export const ALLOWED_URL = '/__skirl/actions-allowed'

function valid(a: unknown): a is Allowance {
  const x = a as Allowance | null
  return typeof x === 'object' && x !== null && Number.isInteger(x.user) && typeof x.topic === 'string' && typeof x.origin === 'string' && typeof x.at === 'number'
}

/** The allowances in a stored document, the malformed ones left out. */
export function allowancesIn(doc: unknown): Allowance[] {
  const list = (doc as { allowed?: unknown } | null)?.allowed
  return Array.isArray(list) ? list.filter(valid) : []
}

async function cache(): Promise<Cache | null> {
  if (typeof caches === 'undefined') return null
  try {
    return await caches.open(ALLOWED_CACHE)
  } catch {
    return null
  }
}

async function readAll(): Promise<Allowance[]> {
  const c = await cache()
  const res = await c?.match(ALLOWED_URL)
  if (!res) return []
  try {
    return allowancesIn(await res.json())
  } catch {
    return []
  }
}

/** This person's allowances on this device, newest first. */
export async function allowancesOf(user: number): Promise<Allowance[]> {
  return (await readAll()).filter((a) => a.user === user).reverse()
}

/**
 * Removes every allowance kept in this browser: at sign-out, the topics and
 * addresses they name are the person's (session/forget.ts). The next
 * sign-in asks again before a button calls anything.
 */
export async function forgetAllowances(): Promise<void> {
  const c = await cache()
  await c?.delete(ALLOWED_URL)
}

/** Removes one allowance: that topic's buttons ask again before calling that address. */
export async function forgetAllowance(a: Pick<Allowance, 'user' | 'topic' | 'origin'>): Promise<void> {
  const c = await cache()
  if (!c) return
  const left = (await readAll()).filter((x) => !(x.user === a.user && x.topic.toLowerCase() === a.topic.toLowerCase() && x.origin === a.origin))
  await c.put(ALLOWED_URL, new Response(JSON.stringify({ v: 1, allowed: left }), { headers: { 'Content-Type': 'application/json' } }))
}
