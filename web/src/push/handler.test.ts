// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from 'vitest'
import F from '../api/fixtures/contract4.json'
import { handlerText, lastErrorText, stepName } from './handler.ts'

// docs/specs/T5.md, section 2: a failing handler in plain words, on the
// delivery log, a message's deliveries and Diagnostics → Devices.

describe('a handler report in plain words', () => {
  it('says the phone showed it and which step of Skirl’s code failed', () => {
    expect(handlerText(F.deliveryHandlerFailed.handler)).toBe(
      "Shown by the phone, but Skirl's code on the device failed at setting the app badge: TypeError (setAppBadge is not a function)",
    )
    for (const step of ['receipt', 'parse', 'badge', 'withdrawn', 'click']) expect(handlerText({ ...F.logRow.handler, step }), step).toMatch(/^Shown by the phone, but Skirl's code on the device failed at /)
  })

  it('says it was shown plainly when its buttons or its picture failed', () => {
    expect(handlerText(F.logRow.handler)).toBe('Shown without its buttons: ReferenceError (Notification is not defined)')
    expect(handlerText({ step: 'image', error: 'TypeError', message: 'bad image', at: 1 })).toBe('Shown without its picture: TypeError (bad image)')
  })

  it('says it arrived but could not be shown when showing it failed', () => {
    expect(handlerText(F.deliveryShowFailed.handler)).toBe("Arrived, but Skirl's code on the device could not show it: TypeError (Failed to execute 'showNotification')")
  })

  it('names every step of the beacon, and keeps one it does not know', () => {
    for (const s of ['receipt', 'parse', 'show', 'actions', 'image', 'badge', 'withdrawn', 'click']) expect(stepName(s), s).not.toBe(s)
    expect(stepName('later')).toBe('later')
    expect(handlerText({ step: 'click', error: 'Error', message: '', at: 1 })).toBe("Shown by the phone, but Skirl's code on the device failed at opening it when tapped: Error")
  })

  it("words a device's last error without a message to tie it to", () => {
    expect(lastErrorText(F.device.last_error)).toBe("Skirl's code on the device failed at setting the app badge: TypeError (setAppBadge is not a function)")
    expect(lastErrorText({ step: 'show', error: 'TypeError', message: 'no navigate', at: 1 })).toBe("Skirl's code on the device could not show a notification: TypeError (no navigate)")
    expect(lastErrorText({ step: 'actions', error: 'TypeError', message: 'x', at: 1 })).toBe("Skirl's code on the device showed a notification without its buttons: TypeError (x)")
  })
})
