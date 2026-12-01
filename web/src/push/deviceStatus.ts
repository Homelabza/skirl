// SPDX-License-Identifier: AGPL-3.0-only

// What a device's status says (SEC3 A2): what is known and how old it is.
// A device that confirmed a notification is receiving, and says when it
// last did; it asks for a fresh test only for one of three reasons, in
// those words; one that never confirmed is waiting for its first; one the
// push service dropped is not receiving. Both device lists use this.

import type { Attention, DeviceEvent } from '../api/types.ts'
import { ago } from '../lib/ago.ts'

export type DeviceFacts = {
  state: string
  last_received_at?: number
  attention?: Attention
  failed_reason?: string
}

export type DeviceStatus = {
  /** The status in words: "Receiving, last confirmed 2 minutes ago". */
  label: string
  icon: 'ok' | 'warning' | 'failed'
  /** Why it asks for a test, when it does. */
  reason?: string
  /** "Send a test" belongs beside it. */
  test: boolean
}

/**
 * A device by the name it was given, "Unnamed device" without one, never by
 * its id: in Settings → Devices, Diagnostics → Devices and the delivery log.
 */
export const deviceName = (label: string | undefined): string => label || 'Unnamed device'

/**
 * Someone's device, as a filter names it: "ann's Chrome on macOS", so two
 * people's "Chrome on macOS" read apart (user: the user name the rows show).
 */
export const ownedDevice = (user: string, label: string | undefined): string => `${user}'s ${label || deviceName(label).toLowerCase()}`

/** The three reasons, in the words the status uses. */
export const ATTENTION: Record<Attention, string> = {
  failed: 'A notification failed to reach it since it last confirmed one',
  build: "Skirl's code on it changed since it last confirmed a notification",
  stale: 'Nothing confirmed for 30 days',
}

export function deviceStatus(d: DeviceFacts, now: Date): DeviceStatus {
  const when = d.last_received_at ? ago(d.last_received_at, now) : ''
  const confirmed = `last confirmed ${/ago$|^just now$|^yesterday$/.test(when) ? when : `on ${when}`}`
  if (d.state === 'failing') return { label: 'Not receiving', icon: 'failed', test: false }
  if (d.state !== 'receiving' || !d.last_received_at) return { label: 'Waiting for its first notification', icon: 'warning', test: true }
  if (d.attention) {
    const why = d.attention === 'failed' && d.failed_reason ? `${ATTENTION.failed} (${d.failed_reason})` : ATTENTION[d.attention]
    return { label: `Receiving, ${confirmed}`, icon: 'warning', reason: why, test: true }
  }
  return { label: `Receiving, ${confirmed}`, icon: 'ok', test: false }
}

/** A line of a device's history in words. */
export function eventText(e: DeviceEvent): string {
  switch (e.kind) {
    case 'confirmed':
      return e.detail ? `Confirmed a notification (Skirl ${e.detail})` : 'Confirmed a notification'
    case 'failed':
      return e.detail ? `A notification failed: ${e.detail}` : 'A notification failed'
    case 'build':
      return e.detail ? `Skirl's code on it changed to ${e.detail}` : "Skirl's code on it changed"
    case 'returned':
      return 'Signed in again on it: the same device'
    case 'new_subscription':
      return e.detail === 'new push key' ? 'Moved to the new push key' : 'Made a new push registration'
  }
  return e.kind
}
