// SPDX-License-Identifier: AGPL-3.0-only

// A stand-in for a browser's push service, for the end-to-end tests.
//
// Playwright's Chromium cannot subscribe to a real push service, so the
// page gets a stub subscription (stubSubscription) whose keys this test
// made. The server sends to this service as to any other (the e2epush build
// allows it on loopback); it decrypts the push with the subscription's
// private key (RFC 8291) and hands the plaintext to the service worker
// through the DevTools protocol, as the real browser would after its push
// service delivered it.

import { createDecipheriv, createECDH, type ECDH, hkdfSync, randomBytes } from 'node:crypto'
import { createServer, type Server } from 'node:http'
import type { CDPSession } from '@playwright/test'

export type Sub = { name: string; endpoint: string; p256dh: string; auth: string; ecdh: ECDH; authKey: Buffer }

export type Pushed = { name: string; headers: Record<string, string | string[] | undefined>; payload: Record<string, unknown> }

const b64url = (b: Buffer) => b.toString('base64url')

/**
 * What Chrome's push service (FCM) refuses before it looks at the
 * subscription (T6): this stand-in refuses the same, with FCM's words, so
 * a header Skirl sends that the real one would refuse fails here too.
 * - Urgency "very-low", which RFC 8030 and Apple allow: FCM answers 400
 *   "invalid urgency header defined. Valid options are: high, normal and
 *   low." (the owner's server on 1.0.0-test.13;
 *   https://zenn.dev/tomokisato/articles/f82dcf5a4850a1), as it does any
 *   other value outside the four, and more than one.
 * - A TTL that is missing or not a whole number of seconds, at least 0.
 * - A body that is not aes128gcm, or more than 4096 bytes (413).
 * - A Topic of more than 32 characters or outside base64url.
 * - A VAPID token whose exp is past or more than 24 hours ahead, or whose
 *   aud is not this service's origin (RFC 8292).
 */
export const FCM_BAD_URGENCY = 'invalid urgency header defined. Valid options are: high, normal and low.'

export function fcmRefusal(headers: Pushed['headers'], body: Buffer, origin: string, now = Date.now()): { status: number; body: string } | null {
  const one = (h: string) => {
    const v = headers[h]
    return Array.isArray(v) ? v : v === undefined ? [] : [v]
  }
  const urgency = one('urgency')
  if (urgency.length > 1 || (urgency.length === 1 && !['high', 'normal', 'low'].includes(urgency[0].trim()))) return { status: 400, body: FCM_BAD_URGENCY }
  const ttl = one('ttl')
  if (ttl.length !== 1 || !/^\d+$/.test(ttl[0].trim())) return { status: 400, body: 'Invalid TTL' }
  if (body.length > 0 && one('content-encoding')[0] !== 'aes128gcm') return { status: 400, body: 'Invalid Content-Encoding' }
  if (body.length > 4096) return { status: 413, body: 'Payload too large' }
  const topic = one('topic')[0]
  if (topic !== undefined && (topic.length > 32 || !/^[A-Za-z0-9_-]*$/.test(topic))) return { status: 400, body: 'Invalid Topic' }
  const auth = one('authorization')[0] ?? ''
  const jwt = /^vapid t=([^,]+),/.exec(auth)?.[1]
  if (!jwt) return { status: 401, body: 'missing VAPID authorization' }
  try {
    const claims = JSON.parse(Buffer.from(jwt.split('.')[1] ?? '', 'base64url').toString()) as { aud?: string; exp?: number }
    if (claims.aud !== origin || typeof claims.exp !== 'number' || claims.exp <= now / 1000 || claims.exp > now / 1000 + 24 * 3600 + 60) return { status: 403, body: 'invalid JWT provided' }
  } catch {
    return { status: 403, body: 'invalid JWT provided' }
  }
  return null
}

/**
 * Apple asks senders not to refresh their VAPID token more than once an
 * hour ("Sending web push notifications in web apps and browsers"), and
 * Skirl reuses one per push service, key and subject (RC1, item 1.4;
 * internal/push/vapid.go). Apple documents no answer to a sender who
 * refreshes sooner, so the stand-in gives none: it notes it, and stop()
 * fails the spec.
 */
export const APPLE_REFRESH_MS = 3600_000

export class FakePushService {
  private server: Server | null = null
  private subs = new Map<string, Sub>()
  readonly received: Pushed[] = []
  /** Where decrypted pushes go: the service worker, via DevTools. */
  deliver: ((plaintext: string) => Promise<void>) | null = null

  readonly port: number

  constructor(port: number) {
    this.port = port
  }

  async start() {
    this.server = createServer((req, res) => {
      const chunks: Buffer[] = []
      req.on('data', (c: Buffer) => chunks.push(c))
      req.on('end', () => {
        void this.handle(req.url ?? '', req.headers, Buffer.concat(chunks)).then(
          (out) => {
            const { status, body } = typeof out === 'number' ? { status: out, body: '' } : out
            res.writeHead(status)
            res.end(body)
          },
          () => {
            res.writeHead(500)
            res.end()
          },
        )
      })
    })
    await new Promise<void>((ok) => this.server?.listen(this.port, '127.0.0.1', ok))
  }

  async stop() {
    await new Promise<void>((ok) => (this.server ? this.server.close(() => ok()) : ok()))
    if (this.refreshedTooSoon.length > 0) throw new Error(`VAPID tokens replaced within Apple's hour:\n${this.refreshedTooSoon.join('\n')}`)
  }

  /** The token last taken per aud, key and subject, and since when. */
  private tokens = new Map<string, { jwt: string; since: number }>()
  /** Each token that replaced another within APPLE_REFRESH_MS. */
  readonly refreshedTooSoon: string[] = []

  private checkRefresh(headers: Pushed['headers'], now = Date.now()) {
    const auth = String(headers.authorization ?? '')
    const m = /^vapid t=([^,]+), k=(\S+)$/.exec(auth)
    if (!m) return
    const [, jwt, key] = m
    const { aud, sub } = JSON.parse(Buffer.from(jwt.split('.')[1] ?? '', 'base64url').toString()) as { aud?: string; sub?: string }
    const id = `${aud} ${key} ${sub}`
    const last = this.tokens.get(id)
    if (last?.jwt === jwt) return
    if (last && now - last.since < APPLE_REFRESH_MS) this.refreshedTooSoon.push(`${aud} ${sub}: after ${Math.round((now - last.since) / 1000)} s`)
    this.tokens.set(id, { jwt, since: now })
  }

  subscription(name: string): Sub {
    const ecdh = createECDH('prime256v1')
    ecdh.generateKeys()
    const authKey = randomBytes(16)
    const sub: Sub = {
      name,
      endpoint: `http://127.0.0.1:${this.port}/push/${name}`,
      p256dh: b64url(ecdh.getPublicKey()),
      auth: b64url(authKey),
      ecdh,
      authKey,
    }
    this.subs.set(name, sub)
    return sub
  }

  /** What the stand-in refused (T6), newest last: the test can tell what Skirl sent. */
  readonly refused: { name: string; headers: Pushed['headers']; status: number; body: string }[] = []

  private async handle(url: string, headers: Pushed['headers'], body: Buffer): Promise<number | { status: number; body: string }> {
    const name = url.replace(/^\/push\//, '')
    const no = fcmRefusal(headers, body, `http://127.0.0.1:${this.port}`)
    if (no) {
      this.refused.push({ name, headers, ...no })
      return no
    }
    this.checkRefresh(headers)
    const sub = this.subs.get(name)
    if (!sub) return 404
    const plaintext = decrypt(sub, body)
    this.received.push({ name, headers, payload: JSON.parse(plaintext) as Record<string, unknown> })
    if (this.deliver) await this.deliver(plaintext)
    return 201
  }
}

/** RFC 8291 (aes128gcm, one record), as a browser decrypts a push. */
function decrypt(sub: Sub, body: Buffer): string {
  const salt = body.subarray(0, 16)
  const idLen = body[20]
  const serverKey = body.subarray(21, 21 + idLen)
  const ct = body.subarray(21 + idLen)
  const secret = sub.ecdh.computeSecret(serverKey)
  const info = Buffer.concat([Buffer.from('WebPush: info\0'), sub.ecdh.getPublicKey(), serverKey])
  const ikm = Buffer.from(hkdfSync('sha256', secret, sub.authKey, info, 32))
  const cek = Buffer.from(hkdfSync('sha256', ikm, salt, Buffer.from('Content-Encoding: aes128gcm\0'), 16))
  const nonce = Buffer.from(hkdfSync('sha256', ikm, salt, Buffer.from('Content-Encoding: nonce\0'), 12))
  const d = createDecipheriv('aes-128-gcm', cek, nonce)
  d.setAuthTag(ct.subarray(ct.length - 16))
  let plain = Buffer.concat([d.update(ct.subarray(0, ct.length - 16)), d.final()])
  let end = plain.length
  while (end > 0 && plain[end - 1] === 0) end--
  if (plain[end - 1] !== 2) throw new Error('no padding delimiter')
  plain = plain.subarray(0, end - 1)
  return plain.toString('utf8')
}

/** The browser's DevTools route into its service worker's push event. */
export async function workerDelivery(cdp: CDPSession, origin: string): Promise<(plaintext: string) => Promise<void>> {
  let registrationId = ''
  cdp.on('ServiceWorker.workerRegistrationUpdated', (e: { registrations: { registrationId: string; scopeURL: string; isDeleted: boolean }[] }) => {
    const r = e.registrations.find((x) => !x.isDeleted && x.scopeURL.startsWith(origin))
    if (r) registrationId = r.registrationId
  })
  await cdp.send('ServiceWorker.enable')
  for (let i = 0; i < 50 && !registrationId; i++) await new Promise((r) => setTimeout(r, 100))
  if (!registrationId) throw new Error('no service worker registration')
  return async (data: string) => {
    await cdp.send('ServiceWorker.deliverPushMessage', { origin, registrationId, data })
  }
}

/**
 * Replaces PushManager in the page with one that hands out this
 * subscription: Playwright's Chromium cannot reach a real push service.
 * Runs in every document; about:blank has no storage, hence the try.
 */
export function stubSubscription(s: { endpoint: string; p256dh: string; auth: string }) {
  const key = (v: string) => Uint8Array.from(atob(v.replace(/-/g, '+').replace(/_/g, '/') + '='.repeat((4 - (v.length % 4)) % 4)), (c) => c.charCodeAt(0)).buffer
  let on = false
  try {
    on = localStorage.getItem('e2e-subscribed') === '1'
  } catch {
    return
  }
  const sub = (options: PushSubscriptionOptionsInit | null) => ({
    endpoint: s.endpoint,
    expirationTime: null,
    options: { userVisibleOnly: true, applicationServerKey: options?.applicationServerKey ?? null },
    getKey: (n: string) => key(n === 'p256dh' ? s.p256dh : s.auth),
    toJSON: () => ({ endpoint: s.endpoint, expirationTime: null, keys: { p256dh: s.p256dh, auth: s.auth } }),
    unsubscribe: async () => {
      on = false
      localStorage.removeItem('e2e-subscribed')
      return true
    },
  })
  PushManager.prototype.subscribe = async function (options?: PushSubscriptionOptionsInit) {
    on = true
    localStorage.setItem('e2e-subscribed', '1')
    return sub(options ?? null) as unknown as PushSubscription
  }
  PushManager.prototype.getSubscription = async function () {
    return on ? (sub(null) as unknown as PushSubscription) : null
  }
}
