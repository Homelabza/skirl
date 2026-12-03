// SPDX-License-Identifier: AGPL-3.0-only

// The service worker, served as /sw.js (docs/specs/M4.md, section 6).
// Hand-written; one file, no imports from the app. This file binds the
// worker's events to the handlers in sw/, handing them the worker's
// globals (sw/env.ts), each one checked first: an engine may lack any of
// them (docs/specs/T5.md, section 1).
//
// - push (sw/handle.ts): the receipt first, on its own; then a
//   notification for every classic push (never a silent one), or, for a
//   declarative push, the one the browser shows itself; the app badge;
//   the notifications of the messages it names as deleted or cleared
//   closed. A step that fails is reported to this server (sw/report.ts).
//   A withdrawal (a push of its own, sent only to Chromium-based browsers
//   and Firefox) shows nothing: it closes the notification of a deleted
//   or cleared message, or replaces it with one line (sw/withdraw.ts).
// - notificationclick (sw/click.ts): open the action's URL, run its http
//   action if the reader allowed that address for the topic on this device
//   (else open the message in the app, which asks), or open the message.
// - notificationclose, and a click (sw/group.ts): the person closed a
//   repeats group's notification; the server sends no more of the group
//   here until it ends.
// - http actions (docs/specs/M6b.md, section 5): this worker is served with
//   connect-src https: http: (the page's own policy stays 'self'), so it
//   makes the request for a page's button and for a notification's. It
//   runs only an action of a message it reads from this server by id,
//   never a request handed to it, and only once the reader agreed to its
//   method and address (SEC2, XSS2).
// - message: skirl-version answers this worker's build on the port it
//   came with; skirl-skip-waiting lets a new version take over.
// - pushsubscriptionchange: subscribe again and re-register the device,
//   naming the subscription it replaces (it stays the same device).
// - A push to a device on a replaced push key: move to the new key once
//   the notification is handled (sw/move.ts, SEC3 DEV3).
// - The app shell: pages network first (the cached / when offline),
//   /assets/* cache first. /api/* and the ntfy routes are left alone.

import { ALLOWED_CACHE, ALLOWED_URL, confirmOf, isRunRequest } from './sw/actions.ts'
import { onClick, run } from './sw/click.ts'
import type { AllowStore, Clients, Env, Fetch } from './sw/env.ts'
import { onClose } from './sw/group.ts'
import { onPush } from './sw/handle.ts'
import { fromBase64url, move, moveOf, type PushManagerLike } from './sw/move.ts'
import { receiptOf } from './sw/payload.ts'

declare const self: ServiceWorkerGlobalScope
declare const __SKIRL_BUILD__: string

const SHELL = `skirl-shell-${__SKIRL_BUILD__}`
const ASSETS = `skirl-assets-${__SKIRL_BUILD__}`
/** Holds the VAPID key and this device's label, for pushsubscriptionchange. */
const CONFIG = 'skirl-config'

/** The http actions' allowances in Cache Storage, or undefined where the worker has none. */
function allowances(g: Record<string, unknown>): AllowStore | undefined {
  const c = g.caches as CacheStorage | undefined
  if (typeof c?.open !== 'function') return undefined
  return {
    read: async () => {
      const r = await (await c.open(ALLOWED_CACHE)).match(ALLOWED_URL)
      return r ? r.json() : null
    },
    write: async (doc) => {
      const body = new Response(JSON.stringify(doc), { headers: { 'Content-Type': 'application/json' } })
      await (await c.open(ALLOWED_CACHE)).put(ALLOWED_URL, body)
    },
  }
}

/** The worker's globals as the handlers use them, each looked up without assuming it exists. */
function env(): Env {
  const g = self as unknown as Record<string, unknown>
  const f: Fetch | undefined = typeof g.fetch === 'function' ? (url, init) => fetch(url, init) : undefined
  return {
    origin: self.location.origin,
    protocol: self.location.protocol,
    build: __SKIRL_BUILD__,
    registration: self.registration,
    Notification: g.Notification,
    navigator: self.navigator,
    clients: g.clients as Clients | undefined,
    fetch: f,
    allowances: allowances(g),
    keepalive: typeof Request === 'function' && 'keepalive' in Request.prototype,
    timeout: typeof AbortSignal === 'function' && typeof AbortSignal.timeout === 'function' ? (ms) => AbortSignal.timeout(ms) : undefined,
    wait: (ms) => new Promise((resolve) => setTimeout(resolve, ms)),
  }
}

self.addEventListener('install', (event) => {
  event.waitUntil(caches.open(SHELL).then((c) => c.add(new Request('/', { cache: 'reload' }))))
})

self.addEventListener('activate', (event) => {
  event.waitUntil(
    (async () => {
      const keep = new Set([SHELL, ASSETS, CONFIG])
      for (const name of await caches.keys()) if (!keep.has(name)) await caches.delete(name)
      const clients = env().clients as { claim?: () => Promise<void> } | undefined
      if (typeof clients?.claim === 'function') await clients.claim()
    })(),
  )
})

// A new version waits until the page asks it to take over ("New version —
// reload"); otherwise it takes over at the next launch.
self.addEventListener('message', (event) => {
  const data = event.data as { type?: string; tag?: string; action?: string } | null
  const port = event.ports[0]
  if (data?.type === 'skirl-skip-waiting') void self.skipWaiting()
  // Which build this worker is: the page compares it with the server's.
  if (data?.type === 'skirl-version' && port) port.postMessage({ build: __SKIRL_BUILD__ })
  // Acts as if the notification with this tag were clicked. The end-to-end
  // tests use it (a headless browser has no notification to click); a page
  // of this origin could open the same URLs itself.
  if (data?.type === 'skirl-click' && data.tag) {
    const e = env()
    const reg = e.registration
    if (typeof reg?.getNotifications === 'function') {
      event.waitUntil(
        // Without getNotifications' tag filter, which in Chromium can lag
        // behind a notification already shown (e2e/push.spec.ts, shownTitles).
        reg.getNotifications().then(
          (ns) => {
            const n = ns.find((x) => x.tag === data.tag)
            return n ? onClick(n, data.action ?? '', e) : undefined
          },
          () => undefined,
        ),
      )
    }
  }
  // A page's http action button; the answer goes back on its port. Sent
  // only if allowed on this device, or confirmed by the reader as it is
  // now (sw/click.ts); a check sends nothing.
  if (isRunRequest(event.data) && port) {
    const d = event.data
    event.waitUntil(run(env(), d.message, d.action, { check: d.check === true, confirm: confirmOf(d) }).then((r) => port.postMessage(r)))
  }
})

self.addEventListener('fetch', (event) => {
  const req = event.request
  if (req.method !== 'GET') return
  const url = new URL(req.url)
  if (url.origin !== self.location.origin || url.pathname.startsWith('/api/')) return
  if (req.mode === 'navigate') {
    event.respondWith(page(req))
  } else if (url.pathname.startsWith('/assets/')) {
    event.respondWith(asset(req))
  }
  // Everything else (the ntfy routes, fonts, icons) goes to the network as usual.
})

async function page(req: Request): Promise<Response> {
  try {
    const res = await fetch(req)
    if (res.ok && (res.headers.get('Content-Type') ?? '').startsWith('text/html')) {
      const copy = res.clone()
      void caches.open(SHELL).then((c) => c.put('/', copy))
    }
    return res
  } catch (err) {
    const cached = await caches.match('/', { cacheName: SHELL })
    if (cached) return cached
    throw err
  }
}

async function asset(req: Request): Promise<Response> {
  const cache = await caches.open(ASSETS)
  const hit = await cache.match(req)
  if (hit) return hit
  const res = await fetch(req)
  if (res.ok) void cache.put(req, res.clone())
  return res
}

self.addEventListener('push', (event) => {
  // A mutable declarative push comes without data, with the Notification
  // the browser made from it instead (not in TypeScript's lib yet).
  const e = event as PushEvent & { notification?: unknown }
  event.waitUntil(onPush(e, env()).then(() => moveIfAsked(e)))
})

// After the notification: a push to a device on a replaced push key asks
// it to move to the new one (sw/move.ts, SEC3 DEV3).
async function moveIfAsked(event: PushEvent & { notification?: unknown }) {
  try {
    const text = event.data ? event.data.text() : null
    if (!moveOf(text)) return
    await move(receiptOf(text, event.notification ?? null), {
      origin: self.location.origin,
      fetch: typeof fetch === 'function' ? (url, init) => fetch(url, init) : undefined,
      pushManager: self.registration.pushManager as unknown as PushManagerLike,
      remember,
    })
  } catch {
    /* the page moves it when Skirl is next opened */
  }
}

/** Keeps the key to subscribe with and the endpoint the server knows, beside the label. */
async function remember(key: string, endpoint: string) {
  const cache = await caches.open(CONFIG)
  const stored = await cache.match('/__skirl/push')
  const doc = stored ? ((await stored.json()) as Record<string, unknown>) : {}
  await cache.put('/__skirl/push', new Response(JSON.stringify({ ...doc, key, endpoint }), { headers: { 'Content-Type': 'application/json' } }))
}

self.addEventListener('notificationclick', (event) => {
  event.waitUntil(onClick(event.notification, event.action, env()))
})

// Fired only when the person closed it (not when a tag replaced it, nor
// when code closed it): not on iPhone and iPad, nor on Firefox for Android
// (docs/help/phones.md).
self.addEventListener('notificationclose', (event) => {
  event.waitUntil(onClose(event.notification, env()))
})

// The push service replaced the subscription: subscribe again with the
// stored key, and tell the server (the session cookie goes with it).
self.addEventListener('pushsubscriptionchange', (event) => {
  event.waitUntil(resubscribe())
})

// It names the subscription it replaces, so the server keeps the device and
// its history (SEC3 A2). A locked session refuses it (40140): the endpoint
// the server knows stays remembered, and the page names it when it
// registers the new subscription once unlocked.
async function resubscribe() {
  const cache = await caches.open(CONFIG)
  const stored = await cache.match('/__skirl/push')
  if (!stored) return
  const { key, label, platform, installed, endpoint } = (await stored.json()) as {
    key: string
    label: string
    platform: string
    installed: boolean
    endpoint?: string
  }
  const sub = await self.registration.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: fromBase64url(key) })
  const json = sub.toJSON()
  const res = await fetch('/api/v1/devices', {
    method: 'POST',
    credentials: 'same-origin',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ endpoint: json.endpoint, keys: json.keys, label, platform, installed, server_key: key, previous_endpoint: endpoint ?? '' }),
  })
  if (res.ok) await remember(key, sub.endpoint)
}
