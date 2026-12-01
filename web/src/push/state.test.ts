// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from 'vitest'
import { cardState, deviceLabel, platformOf, type PushEnv, UNBLOCK, unblockSteps, type Where, whereRunning } from './state.ts'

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
    expect(deviceLabel(platformOf(ua.macChrome), true)).toBe('Chrome on macOS')
    expect(deviceLabel(platformOf(ua.macSafari), false)).toBe('Safari on macOS')
    expect(deviceLabel(platformOf(ua.iphone), true)).toBe('Skirl app on iPhone')
    expect(deviceLabel(platformOf(ua.macSafari, 5), true)).toBe('Skirl app on iPad')
    // Safari's File → Add to Dock: an app of its own, with its own push
    // subscription and permission, not Safari.
    expect(deviceLabel(platformOf(ua.macSafari), true)).toBe('Skirl app on Mac')
  })
})

describe('where Skirl runs, and how to allow notifications again there', () => {
  const ua = {
    macSafari: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/27.0 Safari/605.1.15',
    macChrome: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/158.0.0.0 Safari/537.36',
    macEdge: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/158.0.0.0 Safari/537.36 Edg/158.0.0.0',
    macFirefox: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:150.0) Gecko/20100101 Firefox/150.0',
    // A Safari web app whose user agent says no browser (none seen; the owner's said Safari).
    macWebKit: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko)',
    iphone: 'Mozilla/5.0 (iPhone; CPU iPhone OS 27_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/27.0 Mobile/15E148 Safari/604.1',
    iphoneApp: 'Mozilla/5.0 (iPhone; CPU iPhone OS 27_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148',
    iphoneChrome: 'Mozilla/5.0 (iPhone; CPU iPhone OS 27_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) CriOS/158.0.0.0 Mobile/15E148 Safari/604.1',
    winChrome: 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/158.0.0.0 Safari/537.36',
    winEdge: 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/158.0.0.0 Safari/537.36 Edg/158.0.0.0',
    winFirefox: 'Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:150.0) Gecko/20100101 Firefox/150.0',
    linuxChrome: 'Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/158.0.0.0 Safari/537.36',
    android: 'Mozilla/5.0 (Linux; Android 16; Pixel 10) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/158.0.0.0 Mobile Safari/537.36',
    androidFirefox: 'Mozilla/5.0 (Android 16; Mobile; rv:150.0) Gecko/150.0 Firefox/150.0',
    androidSamsung: 'Mozilla/5.0 (Linux; Android 16; SM-S931B) AppleWebKit/537.36 (KHTML, like Gecko) SamsungBrowser/29.0 Chrome/138.0.0.0 Mobile Safari/537.36',
    unknown: 'curl/8.0',
  }
  // [user agent, touch points, standalone (display-mode or navigator.standalone), where]
  const cases: [keyof typeof ua, number, boolean, Where][] = [
    ['iphoneApp', 0, true, 'home-screen-app'],
    ['iphone', 0, true, 'home-screen-app'],
    // An iPhone tab has no notifications at all (the card asks to add it to the Home Screen first).
    ['iphone', 0, false, 'home-screen-app'],
    ['iphoneChrome', 0, false, 'home-screen-app'],
    ['macSafari', 5, true, 'home-screen-app'], // iPadOS says it is a Mac, with touch
    ['macSafari', 0, true, 'dock-app'],
    ['macWebKit', 0, true, 'dock-app'],
    ['macSafari', 0, false, 'safari-tab'],
    ['macChrome', 0, true, 'chrome-app'],
    ['winChrome', 0, true, 'chrome-app'],
    ['linuxChrome', 0, true, 'chrome-app'],
    ['macEdge', 0, true, 'edge-app'],
    ['winEdge', 0, true, 'edge-app'],
    ['macFirefox', 0, false, 'firefox'],
    ['winFirefox', 0, false, 'firefox'],
    ['macChrome', 0, false, 'browser-tab'],
    ['winChrome', 0, false, 'browser-tab'],
    ['linuxChrome', 0, false, 'browser-tab'],
    ['macEdge', 0, false, 'browser-tab'],
    ['winEdge', 0, false, 'browser-tab'],
    ['android', 0, true, 'android-app'],
    ['android', 0, false, 'android-chrome'],
    ['androidFirefox', 0, false, 'other'],
    ['androidSamsung', 0, false, 'other'],
    ['androidSamsung', 0, true, 'other'],
    ['macWebKit', 0, false, 'other'],
    ['unknown', 0, false, 'other'],
  ]

  for (const [agent, touch, standalone, where] of cases) {
    it(`${agent}${touch ? ', touch' : ''}${standalone ? ', standalone' : ''}: ${where}`, () => {
      const p = platformOf(ua[agent], touch)
      expect(whereRunning(p, standalone)).toBe(where)
      expect(unblockSteps(p, standalone)).toBe(UNBLOCK[where].steps)
    })
  }

  it('reaches every row of the table, and each row says something of its own', () => {
    expect(new Set(cases.map((c) => c[3]))).toEqual(new Set(Object.keys(UNBLOCK)))
    const steps = Object.values(UNBLOCK).map((r) => r.steps)
    expect(new Set(steps).size).toBe(steps.length)
    for (const r of Object.values(UNBLOCK)) {
      expect(r.where).toMatch(/^[A-Z]/)
      expect(r.steps).toMatch(/^[A-Z].*\.$/)
    }
  })

  it('sends a Dock app to System Settings, not to Safari’s website settings', () => {
    const dock = unblockSteps(platformOf(ua.macSafari), true)
    expect(dock).toContain('apart from Safari')
    expect(dock).toContain('System Settings, then Notifications, then Skirl')
    expect(dock).not.toContain('Websites')
    expect(unblockSteps(platformOf(ua.macSafari), false)).toContain('In Safari, open Settings, then Websites, then Notifications')
  })

  it('sends an installed app to the app’s settings, not to an address it has no bar for', () => {
    for (const w of ['home-screen-app', 'dock-app', 'chrome-app', 'android-app'] as const) expect(UNBLOCK[w].steps).not.toContain('left of the address')
    expect(UNBLOCK['android-chrome'].steps).toMatch(/^Tap /)
  })
})
