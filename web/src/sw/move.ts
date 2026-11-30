// SPDX-License-Identifier: AGPL-3.0-only

// Moving to the server's new push key (SEC3 DEV3; internal/push/rotate.go).
// When an admin replaced the push key pair, each push to a device still on
// the old one says move. The worker then asks this server for the current
// public key with that push's receipt token, makes a new subscription with
// it, and sends it with the same token: the same device, with its history
// and its sign-in. The token is the only proof, as for the receipt, so a
// locked session does not stop it (no cookie goes). The key never comes
// from the push itself: a push forged with a leaked old key carries no
// token this server knows, and gets no key.

import type { Fetch } from './env.ts'

export type PushSub = {
  readonly endpoint: string
  toJSON(): { endpoint?: string; keys?: Record<string, string> }
  unsubscribe(): Promise<boolean>
}

export type PushManagerLike = {
  getSubscription(): Promise<PushSub | null>
  subscribe(options: { userVisibleOnly: boolean; applicationServerKey: Uint8Array<ArrayBuffer> }): Promise<PushSub>
}

export type MoveEnv = {
  origin: string
  fetch: Fetch | undefined
  pushManager: PushManagerLike | undefined
  /**
   * Keeps the key the worker subscribes with from now on and the endpoint
   * the server knows this device by (for pushsubscriptionchange, and for
   * the page, which names it when it registers a subscription the server
   * does not know yet).
   */
  remember(key: string, endpoint: string): Promise<void>
}

/** A public key as /push/key gives it: 65 bytes, base64url. */
const KEY = /^[A-Za-z0-9_-]{86,88}$/

/** Whether the push asks its device to move: notification.data.skirl.move. Never throws. */
export function moveOf(text: string | null | undefined): boolean {
  if (!text) return false
  try {
    const doc = JSON.parse(text) as { notification?: { data?: { skirl?: { move?: unknown } } } }
    return doc?.notification?.data?.skirl?.move === true
  } catch {
    return false
  }
}

export function fromBase64url(s: string): Uint8Array<ArrayBuffer> {
  const b64 = s.replace(/-/g, '+').replace(/_/g, '/') + '='.repeat((4 - (s.length % 4)) % 4)
  const bin = atob(b64)
  const out = new Uint8Array(new ArrayBuffer(bin.length))
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i)
  return out
}

/**
 * Moves this device to the server's current key, for the push whose
 * receipt token is token: "moved", "nothing" (nothing to move, or no way
 * to), or "failed" (subscribed again, but the server did not take it; the
 * page registers it the next time Skirl is opened, naming the old one).
 */
export async function move(token: string, env: MoveEnv): Promise<'moved' | 'nothing' | 'failed'> {
  const f = env.fetch
  const pm = env.pushManager
  if (!token || !f || !pm) return 'nothing'
  const asked = await f(`${env.origin}/api/v1/receipts/${token}/key`, { method: 'POST', credentials: 'omit' })
  if (!asked.ok) return 'nothing'
  const key = ((await asked.json()) as { public_key?: unknown }).public_key
  if (typeof key !== 'string' || !KEY.test(key)) return 'nothing'
  const old = await pm.getSubscription()
  const before = old?.endpoint ?? ''
  // A subscription with another key cannot be made while this one stands.
  if (old) await old.unsubscribe()
  const sub = await pm.subscribe({ userVisibleOnly: true, applicationServerKey: fromBase64url(key) })
  const json = sub.toJSON()
  const sent = await f(`${env.origin}/api/v1/receipts/${token}/move`, {
    method: 'POST',
    credentials: 'omit',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ endpoint: json.endpoint, keys: json.keys }),
  })
  await env.remember(key, sent.ok ? sub.endpoint : before)
  return sent.ok ? 'moved' : 'failed'
}
