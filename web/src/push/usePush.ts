// SPDX-License-Identifier: AGPL-3.0-only

import { useQueryClient } from '@tanstack/react-query'
import { useCallback, useEffect, useRef, useSyncExternalStore } from 'react'
import { pushKeys, useDevices } from '../api/push.ts'
import { keys } from '../api/queries.ts'
import { api } from '../api/client.ts'
import type { Device, PushKey, User } from '../api/types.ts'
import {
  browserEnv,
  currentSubscription,
  disable,
  enable,
  madeWith,
  moveToKey,
  pushOwner,
  registerDevice,
  setPushOwner,
  sha256Hex,
  thisDevice,
} from './client.ts'
import { type CardState, cardState, type Permission } from './state.ts'
import { updateSoon } from './worker.ts'

// What this browser knows, shared by every component that shows it: the
// permission and the hash of its push subscription's endpoint.
type Local = { permission: Permission; endpointHash: string | null; loaded: boolean }

let local: Local = { permission: 'default', endpointHash: null, loaded: false }
const listeners = new Set<() => void>()

function setLocal(next: Partial<Local>) {
  local = { ...local, ...next }
  for (const l of listeners) l()
}

/** Reads the permission and the subscription again. */
export async function refreshLocal() {
  const env = browserEnv()
  let endpointHash: string | null = null
  if (env.pushSupported && env.secure) {
    try {
      const sub = await currentSubscription()
      endpointHash = sub ? await sha256Hex(sub.endpoint) : null
    } catch {
      endpointHash = null
    }
  }
  setLocal({ permission: env.permission, endpointHash, loaded: true })
}

let watching = false

// The permission can change in the browser's own settings: follow it.
function watchPermission() {
  if (watching || !navigator.permissions?.query) return
  watching = true
  void navigator.permissions
    .query({ name: 'notifications' })
    .then((p) => {
      p.onchange = () => void refreshLocal()
    })
    .catch(() => undefined)
}

function subscribe(l: () => void) {
  watchPermission()
  listeners.add(l)
  return () => listeners.delete(l)
}

export type PushStatus = {
  state: CardState
  /** This browser's device row, when it has one. */
  device: Device | undefined
  /** The device row exists but the push service said the registration is gone. */
  stale: boolean
  standalone: boolean
  loaded: boolean
  /** Turns notifications on (call from a tap), then sends a test. */
  turnOn: () => Promise<Device>
  turnOff: () => Promise<void>
}

export function usePush(): PushStatus {
  const qc = useQueryClient()
  const l = useSyncExternalStore(subscribe, () => local)
  // Only this browser's row matters here: refetched at the slower pace (api/spacing.ts).
  const devices = useDevices(true, true)
  useEffect(() => {
    if (!l.loaded) void refreshLocal()
  }, [l.loaded])
  const env = browserEnv()
  const device = l.endpointHash ? devices.data?.find((d) => d.endpoint_hash === l.endpointHash) : undefined
  const stale = device?.state === 'failing'
  const state = cardState({ ...env, permission: l.permission, subscribed: !!device && !stale })

  const turnOn = useCallback(async () => {
    try {
      const d = await enable(stale)
      setPushOwner(qc.getQueryData<User>(keys.me)?.id ?? null)
      return d
    } finally {
      await refreshLocal()
      await qc.invalidateQueries({ queryKey: pushKeys.devices })
    }
  }, [qc, stale])
  const turnOff = useCallback(async () => {
    try {
      await disable(devices.data)
    } finally {
      await refreshLocal()
      await qc.invalidateQueries({ queryKey: pushKeys.devices })
    }
  }, [qc, devices.data])

  return { state, device, stale, standalone: env.standalone, loaded: l.loaded && devices.isSuccess, turnOn, turnOff }
}

/**
 * Keeps the server's row in step with this browser, once per page load:
 * a subscription the server does not know is registered again when it was
 * turned on by the person signed in now (signing in again after Sign out,
 * a password change or Sign out everywhere: the server removed the device
 * with the session, DEV1, and the browser kept the subscription, so no
 * permission is asked); a device set up from another session, or before
 * devices were tied to one, is tied to this one; a change of "installed" is recorded.
 * A sign-in on a shared computer registers nothing. And whenever the
 * server says this device's worker is old (needs_update, docs/specs/T5.md),
 * the new one is fetched and takes over at once.
 */
export function usePushSync(user: User) {
  const done = useRef(false)
  const qc = useQueryClient()
  // Only this browser's row matters here: refetched at the slower pace (api/spacing.ts).
  const devices = useDevices(true, true)
  const l = useSyncExternalStore(subscribe, () => local)
  // Whenever the server says so: at start, and when the devices are read again.
  const old = !!l.endpointHash && !!devices.data?.find((d) => d.endpoint_hash === l.endpointHash)?.needs_update
  useEffect(() => {
    if (old) updateSoon()
  }, [old])
  useEffect(() => {
    if (done.current || !devices.isSuccess) return
    done.current = true
    void (async () => {
      const env = browserEnv()
      if (!env.pushSupported || !env.secure || env.permission !== 'granted') return
      const sub = await currentSubscription().catch(() => null)
      if (!sub) return
      if (user.session?.kind === 'shared') return
      const hash = await sha256Hex(sub.endpoint)
      const mine = devices.data.find((d) => d.endpoint_hash === hash)
      const owner = pushOwner()
      // Turned on here by someone else: theirs, not to be taken over.
      if (!mine && owner !== user.id) return
      if (mine && owner === null) setPushOwner(user.id) // a device from before devices had an owner
      // Made with a push key the server has replaced since (SEC3 DEV3), or
      // another server's at this address: a new subscription with the
      // current key, the same device.
      const key = await api<PushKey>('/push/key')
        .then((k) => k.public_key)
        .catch(() => '')
      if (key && !madeWith(sub, key)) {
        try {
          await moveToKey(sub, key)
          await qc.invalidateQueries({ queryKey: pushKeys.devices })
        } catch {
          /* the card offers to turn notifications on again */
        }
        await refreshLocal()
        return
      }
      if (mine && mine.installed === thisDevice().installed && (mine.session === 'this' || mine.session === undefined)) return
      if (mine?.state === 'failing') return // needs a fresh subscription: the card offers it
      try {
        await registerDevice(sub)
        await qc.invalidateQueries({ queryKey: pushKeys.devices })
      } catch {
        /* the card shows what is wrong */
      }
      await refreshLocal()
    })()
  }, [devices.isSuccess, devices.data, qc, user.id, user.session?.kind])
}
