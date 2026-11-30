// SPDX-License-Identifier: AGPL-3.0-only

// Which of the six states the "Notifications on this device" card shows
// (docs/specs/M4.md, section 7). Pure, from facts about the browser.

export type Permission = 'default' | 'granted' | 'denied'

export type PushEnv = {
  /** isSecureContext: https, or http on localhost. */
  secure: boolean
  /** An iPhone or iPad (iPadOS reports itself as a Mac with touch). */
  ios: boolean
  /** Running as an installed (Home Screen) web app. */
  standalone: boolean
  /** Service workers, the Push API and notifications are all there. */
  pushSupported: boolean
  permission: Permission
  /** This browser has a push subscription and the server knows the device. */
  subscribed: boolean
}

export type CardState =
  | 'needs-https' // 1. plain HTTP: no button
  | 'install' // 2. iPhone/iPad Safari, not installed: the install guide
  | 'unsupported' // 3. no push in this browser
  | 'ask' // 4. permission not asked yet (or granted, but off on this device)
  | 'blocked' // 5. permission denied
  | 'on' // 6. receiving

export function cardState(e: PushEnv): CardState {
  if (!e.secure) return 'needs-https'
  // Safari on iOS hides the Push API outside a Home Screen app, so this
  // comes before the support check.
  if (e.ios && !e.standalone) return 'install'
  if (!e.pushSupported) return 'unsupported'
  if (e.permission === 'denied') return 'blocked'
  if (e.permission === 'granted' && e.subscribed) return 'on'
  return 'ask'
}

/** The browser and system, coarsely, for labels and instructions. */
export type Platform = { browser: string; os: string }

export function platformOf(ua: string, maxTouchPoints = 0): Platform {
  const ipad = /iPad/.test(ua) || (/Macintosh/.test(ua) && maxTouchPoints > 1)
  const os = /iPhone|iPod/.test(ua)
    ? 'iOS'
    : ipad
      ? 'iPadOS'
      : /Android/.test(ua)
        ? 'Android'
        : /Windows/.test(ua)
          ? 'Windows'
          : /Mac OS X|Macintosh/.test(ua)
            ? 'macOS'
            : /CrOS/.test(ua)
              ? 'ChromeOS'
              : /Linux/.test(ua)
                ? 'Linux'
                : 'Unknown'
  const browser = /Edg\//.test(ua)
    ? 'Edge'
    : /Firefox\/|FxiOS/.test(ua)
      ? 'Firefox'
      : /SamsungBrowser/.test(ua)
        ? 'Samsung Internet'
        : /Chrome\/|CriOS/.test(ua)
          ? 'Chrome'
          : /Safari\//.test(ua)
            ? 'Safari'
            : 'Browser'
  return { browser, os }
}

/** "Chrome on macOS". */
export function deviceLabel(p: Platform, standalone: boolean): string {
  if (standalone && (p.os === 'iOS' || p.os === 'iPadOS')) return `Skirl app on ${p.os === 'iOS' ? 'iPhone' : 'iPad'}`
  return `${p.browser} on ${p.os}`
}

/** How to allow notifications again once they are blocked. */
export function unblockSteps(p: Platform, standalone: boolean): string {
  if ((p.os === 'iOS' || p.os === 'iPadOS') && standalone) {
    return 'Open the Settings app, then Notifications, then Skirl, and turn on Allow Notifications.'
  }
  switch (p.browser) {
    case 'Firefox':
      return 'Click the icon to the left of the address, clear the blocked notifications permission, then reload this page.'
    case 'Safari':
      return 'In Safari, open Settings, then Websites, then Notifications, and set this site to Allow. Then reload this page.'
    default:
      return 'Click the icon to the left of the address, open Site settings, set Notifications to Allow, then reload this page.'
  }
}
