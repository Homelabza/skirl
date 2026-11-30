// SPDX-License-Identifier: AGPL-3.0-only

// A failure the service worker reported (docs/specs/T5.md, section 2), in
// plain words: on a delivery (its lines, the delivery log, a test's
// result) and on a device (Diagnostics → Devices).

import type { HandlerReport } from '../api/types.ts'

/** The worker's steps (the beacon's "step"), as what it was doing. */
const STEPS: Record<string, string> = {
  receipt: 'confirming it arrived',
  parse: 'reading the notification',
  show: 'showing it',
  actions: 'adding its buttons',
  image: 'adding its picture',
  badge: 'setting the app badge',
  withdrawn: 'closing the notifications of deleted messages',
  click: 'opening it when tapped',
}

export function stepName(step: string): string {
  return STEPS[step] ?? step
}

/** "TypeError (x is not a function)", or the name alone. */
export function errorOf(h: HandlerReport): string {
  const name = h.error || 'Error'
  return h.message ? `${name} (${h.message})` : name
}

/**
 * A delivery's report. show: Skirl's notification was not shown, or only
 * its title (a browser that shows the declared notification itself, as an
 * iPhone does, never reports it); actions or image: it was shown plainly,
 * without them; any other step failed around a notification shown.
 */
export function handlerText(h: HandlerReport): string {
  switch (h.step) {
    case 'show':
      return `Arrived, but Skirl's code on the device could not show it: ${errorOf(h)}`
    case 'actions':
      return `Shown without its buttons: ${errorOf(h)}`
    case 'image':
      return `Shown without its picture: ${errorOf(h)}`
    default:
      return `Shown by the phone, but Skirl's code on the device failed at ${stepName(h.step)}: ${errorOf(h)}`
  }
}

/** A device's newest report, without a message to tie it to. */
export function lastErrorText(h: HandlerReport): string {
  switch (h.step) {
    case 'show':
      return `Skirl's code on the device could not show a notification: ${errorOf(h)}`
    case 'actions':
      return `Skirl's code on the device showed a notification without its buttons: ${errorOf(h)}`
    case 'image':
      return `Skirl's code on the device showed a notification without its picture: ${errorOf(h)}`
    default:
      return `Skirl's code on the device failed at ${stepName(h.step)}: ${errorOf(h)}`
  }
}
