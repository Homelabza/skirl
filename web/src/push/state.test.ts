// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from 'vitest'
import { cardState, deviceLabel, platformOf, type PushEnv, unblockSteps } from './state.ts'

const base: PushEnv = { secure: true, ios: false, standalone: false, pushSupported: true, permission: 'default', subscribed: false }

describe('cardState', () => {
  it('picks one of the six states, in order', () => {
    expect(cardState({ ...base, secure: false })).toBe('needs-https')
    expect(cardState({ ...base, secure: false, ios: true, permission: 'granted', subscribed: true })).toBe('needs-https')
    expect(cardState({ ...base, ios: true, pushSupported: false })).toBe('install')
    expect(cardState({ ...base, pushSupported: false })).toBe('unsupported')
    expect(cardState({ ...base, ios: true, standalone: true, pushSupported: false })).toBe('unsupported')
    expect(cardState({ ...base })).toBe('ask')
    expect(cardState({ ...base, permission: 'denied' })).toBe('blocked')
    expect(cardState({ ...base, permission: 'denied', subscribed: true })).toBe('blocked')
    expect(cardState({ ...base, permission: 'granted', subscribed: true })).toBe('on')
    expect(cardState({ ...base, ios: true, standalone: true, permission: 'granted', subscribed: true })).toBe('on')
  })

  it('asks again when permission stands but this device was turned off', () => {
    expect(cardState({ ...base, permission: 'granted', subscribed: false })).toBe('ask')
  })
})

describe('platform', () => {
  const ua = {
    macChrome: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/141.0.0.0 Safari/537.36',
    macSafari: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.0 Safari/605.1.15',
    iphone: 'Mozilla/5.0 (iPhone; CPU iPhone OS 26_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.0 Mobile/15E148 Safari/604.1',
    android: 'Mozilla/5.0 (Linux; Android 15; Pixel 9) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/141.0.0.0 Mobile Safari/537.36',
    firefox: 'Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:146.0) Gecko/20100101 Firefox/146.0',
    edge: 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/141.0.0.0 Safari/537.36 Edg/141.0.0.0',
  }
  it('names browser and system', () => {
    expect(platformOf(ua.macChrome)).toEqual({ browser: 'Chrome', os: 'macOS' })
    expect(platformOf(ua.macSafari)).toEqual({ browser: 'Safari', os: 'macOS' })
    expect(platformOf(ua.macSafari, 5)).toEqual({ browser: 'Safari', os: 'iPadOS' })
    expect(platformOf(ua.iphone)).toEqual({ browser: 'Safari', os: 'iOS' })
    expect(platformOf(ua.android)).toEqual({ browser: 'Chrome', os: 'Android' })
    expect(platformOf(ua.firefox)).toEqual({ browser: 'Firefox', os: 'Windows' })
    expect(platformOf(ua.edge)).toEqual({ browser: 'Edge', os: 'Windows' })
  })
  it('labels the device', () => {
    expect(deviceLabel(platformOf(ua.macChrome), false)).toBe('Chrome on macOS')
    expect(deviceLabel(platformOf(ua.iphone), true)).toBe('Skirl app on iPhone')
  })
  it('explains how to unblock in this browser', () => {
    expect(unblockSteps(platformOf(ua.firefox), false)).toMatch(/blocked notifications permission/)
    expect(unblockSteps(platformOf(ua.macSafari), false)).toMatch(/Websites, then Notifications/)
    expect(unblockSteps(platformOf(ua.iphone), true)).toMatch(/Settings app/)
    expect(unblockSteps(platformOf(ua.macChrome), false)).toMatch(/Site settings/)
  })
})
