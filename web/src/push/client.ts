// SPDX-License-Identifier: AGPL-3.0-only

// This browser's side of web push: the service worker registration, the
// push subscription, and the device row on the server.

import { api } from '../api/client.ts'
import type { Device } from '../api/types.ts'
import { deviceLabel, platformOf, type PushEnv } from './state.ts'
import { askBuild } from './worker.ts'

const CONFIG_CACHE = 'skirl-config'
const CONFIG_URL = '/__skirl/push'

/** The facts the card state is worked out from (all but "subscribed"). */
export function browserEnv(): Omit<PushEnv, 'subscribed'> {
  const nav = navigator as Navigator & { standalone?: boolean }
  const p = platformOf(navigator.userAgent, navigator.maxTouchPoints)
  const pushSupported = 'serviceWorker' in navigator && 'PushManager' in window && 'Notification' in window
  return {
    secure: window.isSecureContext,
    ios: p.os === 'iOS' || p.os === 'iPadOS',
    standalone: nav.standalone === true || window.matchMedia('(display-mode: standalone)').matches,
    pushSupported,
    permission: 'Notification' in window ? Notification.permission : 'default',
  }
}

export function thisDevice() {
  const env = browserEnv()
  const p = platformOf(navigator.userAgent, navigator.maxTouchPoints)
  return { label: deviceLabel(p, env.standalone), platform: p.os, installed: env.standalone }
}

/** SHA-256 of a string, hex: matches a device's endpoint_hash. */
export async function sha256Hex(s: string): Promise<string> {
  const buf = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(s))
  return Array.from(new Uint8Array(buf), (b) => b.toString(16).padStart(2, '0')).join('')
}

export function fromBase64url(s: string): Uint8Array<ArrayBuffer> {
  const b64 = s.replace(/-/g, '+').replace(/_/g, '/') + '='.repeat((4 - (s.length % 4)) % 4)
  const bin = atob(b64)
  const out = new Uint8Array(new ArrayBuffer(bin.length))
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i)
  return out
}

async function registration(): Promise<ServiceWorkerRegistration | undefined> {
  if (!('serviceWorker' in navigator)) return undefined
  return navigator.serviceWorker.getRegistration('/')
}

/** This browser's push subscription, if any. */
export async function currentSubscription(): Promise<PushSubscription | null> {
  const reg = await registration()
  return reg ? reg.pushManager.getSubscription() : null
}

function sameKey(sub: PushSubscription, key: Uint8Array): boolean {
  const k = sub.options.applicationServerKey
  if (!k) return true // not reported by this browser: assume it matches
  const a = new Uint8Array(k)
  return a.length === key.length && a.every((v, i) => v === key[i])
}

export class PermissionRefused extends Error {
  readonly permission: NotificationPermission
  constructor(p: NotificationPermission) {
    super(`notification permission ${p}`)
    this.name = 'PermissionRefused'
    this.permission = p
  }
}

/** The key a subscription was made with, base64url; "" where the browser does not say. */
export function keyOf(sub: PushSubscription): string {
  const k = sub.options?.applicationServerKey
  if (!k) return ''
  const bin = String.fromCharCode(...new Uint8Array(k))
  return btoa(bin).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')
}

type Config = { key?: string; label?: string; platform?: string; installed?: boolean; endpoint?: string }

async function readConfig(): Promise<Config> {
  try {
    const r = await (await caches.open(CONFIG_CACHE)).match(CONFIG_URL)
    return r ? ((await r.json()) as Config) : {}
  } catch {
    return {}
  }
}

/** Keeps what the worker needs for pushsubscriptionchange, and the endpoint the server knows. */
async function writeConfig(c: Config) {
  try {
    const cache = await caches.open(CONFIG_CACHE)
    await cache.put(CONFIG_URL, new Response(JSON.stringify({ ...(await readConfig()), ...c }), { headers: { 'Content-Type': 'application/json' } }))
  } catch {
    /* no cache storage: the worker cannot resubscribe by itself */
  }
}

/**
 * Sends the subscription to the server: the device row for this browser,
 * with the build of its worker and the key the subscription was made with.
 * A subscription the server does not know names the one it replaces
 * (previous, or the one the worker last registered): it stays the same
 * device, with its history (SEC3 A2, DEV3).
 */
export async function registerDevice(sub: PushSubscription, previous?: string): Promise<Device> {
  const json = sub.toJSON()
  const reg = await registration().catch(() => undefined)
  const build = (await askBuild(reg?.active).catch(() => null)) ?? ''
  const known = (await readConfig()).endpoint
  const before = previous ?? (known && known !== sub.endpoint ? known : '')
  const d = await api<Device>('/devices', {
    method: 'POST',
    body: { endpoint: json.endpoint, keys: json.keys, ...thisDevice(), build, server_key: keyOf(sub), previous_endpoint: before },
  })
  await writeConfig({ endpoint: sub.endpoint })
  return d
}

/**
 * The server's push key changed since this subscription was made (an admin
 * replaced it, SEC3 DEV3): make a new one with the current key, without
 * asking (the permission stands), and register it naming the old one.
 */
export async function moveToKey(sub: PushSubscription, key: string): Promise<Device> {
  const reg = await navigator.serviceWorker.ready
  const old = sub.endpoint
  await sub.unsubscribe()
  const fresh = await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: fromBase64url(key) })
  await writeConfig({ key })
  return registerDevice(fresh, old)
}

/** Whether a subscription was made with this key (true where the browser does not say). */
export function madeWith(sub: PushSubscription, key: string): boolean {
  return sameKey(sub, fromBase64url(key))
}

/**
 * Turns notifications on in this browser. Call it straight from a tap: the
 * permission prompt only opens from one. With fresh, an existing
 * subscription is replaced (its push registration is gone).
 */
export async function enable(fresh = false): Promise<Device> {
  // First, before any await, so the tap still counts.
  const permission = await Notification.requestPermission()
  if (permission !== 'granted') throw new PermissionRefused(permission)
  const reg = await navigator.serviceWorker.ready
  const { public_key: key } = await api<{ public_key: string }>('/push/key')
  const keyBytes = fromBase64url(key)
  let sub = await reg.pushManager.getSubscription()
  if (sub && (fresh || !sameKey(sub, keyBytes))) {
    await sub.unsubscribe()
    sub = null
  }
  const previous = (await readConfig()).endpoint
  sub ??= await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: keyBytes })
  // For pushsubscriptionchange: the worker subscribes again with this.
  await writeConfig({ key, ...thisDevice() })
  return registerDevice(sub, previous && previous !== sub.endpoint ? previous : '')
}

// Whose notifications this browser's push subscription was turned on for
// (a user id). Signing out keeps the subscription (the server forgets the
// device, DEV1), so that signing in again as the same person re-registers
// it without asking; someone else signing in here does not get it.
const OWNER_KEY = 'skirl.push.owner'

export function pushOwner(): number | null {
  try {
    const v = Number(localStorage.getItem(OWNER_KEY))
    return Number.isInteger(v) && v > 0 ? v : null
  } catch {
    return null
  }
}

export function setPushOwner(id: number | null) {
  try {
    if (id === null) localStorage.removeItem(OWNER_KEY)
    else localStorage.setItem(OWNER_KEY, String(id))
  } catch {
    /* storage blocked: the next sign-in asks to turn notifications on */
  }
}

/**
 * Closes the notifications this browser shows for Skirl and clears the app
 * badge: at sign-out, what they say is the previous person's.
 */
export async function clearShown(): Promise<void> {
  const nav = navigator as Navigator & { clearAppBadge?: () => Promise<void> }
  await nav.clearAppBadge?.().catch(() => undefined)
  const reg = await registration()
  if (!reg || typeof reg.getNotifications !== 'function') return
  for (const n of await reg.getNotifications()) n.close()
}

/**
 * Turns notifications off in this browser: unsubscribe first, then remove
 * the device row (found by its endpoint) so nothing is queued for it.
 */
export async function disable(devices: Device[] | undefined): Promise<void> {
  const sub = await currentSubscription()
  if (!sub) return
  const hash = await sha256Hex(sub.endpoint)
  await sub.unsubscribe().catch(() => false)
  const list = devices ?? (await api<Device[]>('/devices', { allow401: true }).catch(() => []))
  const mine = list.find((d) => d.endpoint_hash === hash)
  if (mine) await api<void>(`/devices/${mine.id}`, { method: 'DELETE', allow401: true }).catch(() => undefined)
  setPushOwner(null)
  try {
    await (await caches.open(CONFIG_CACHE)).delete(CONFIG_URL)
  } catch {
    /* nothing stored */
  }
}
