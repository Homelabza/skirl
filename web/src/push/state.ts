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

/**
 * "Chrome on macOS". The Home Screen app and the Dock app are apps of
 * their own, with their own push subscription and permission, not the
 * browser they were added from.
 */
export function deviceLabel(p: Platform, standalone: boolean): string {
  if (standalone && (p.os === 'iOS' || p.os === 'iPadOS')) return `Skirl app on ${p.os === 'iOS' ? 'iPhone' : 'iPad'}`
  if (whereRunning(p, standalone) === 'dock-app') return 'Skirl app on Mac'
  return `${p.browser} on ${p.os}`
}

/**
 * Where Skirl runs, as far as allowing notifications goes: each has its
 * own place for the permission (docs/specs/RC4.md, section 7).
 */
export type Where =
  | 'home-screen-app' // iPhone or iPad: notifications come only to the Home Screen app
  | 'dock-app' // Mac: Safari's File → Add to Dock, an app apart from Safari
  | 'safari-tab' // Mac: Safari
  | 'chrome-app' // Chrome installed as an app on a computer
  | 'edge-app' // Edge installed as an app on a computer
  | 'firefox' // Firefox on a computer
  | 'browser-tab' // Chrome or Edge in a tab on a computer
  | 'android-app' // installed from Chrome on Android
  | 'android-chrome' // Chrome on Android, in a tab
  | 'other'

/** Where Skirl runs, from the browser and system and whether it runs as an installed app. */
export function whereRunning(p: Platform, standalone: boolean): Where {
  // An iPhone or iPad tab has no notifications at all: the card asks for the Home Screen app first.
  if (p.os === 'iOS' || p.os === 'iPadOS') return 'home-screen-app'
  if (p.os === 'Android') {
    if (p.browser !== 'Chrome') return 'other'
    return standalone ? 'android-app' : 'android-chrome'
  }
  if (standalone) {
    if (p.browser === 'Chrome') return 'chrome-app'
    if (p.browser === 'Edge') return 'edge-app'
    // Only Safari adds a site to the Dock; its web apps say they are Safari.
    if (p.os === 'macOS' && (p.browser === 'Safari' || p.browser === 'Browser')) return 'dock-app'
  }
  switch (p.browser) {
    case 'Safari':
      return 'safari-tab'
    case 'Firefox':
      return 'firefox'
    case 'Chrome':
    case 'Edge':
      return 'browser-tab'
    default:
      return 'other'
  }
}

/**
 * How to allow notifications again once they are blocked, for each place
 * Skirl runs: where names the place as Help → Phones does, whose table is
 * made from this one (web/tools/helpUnblock.test.ts). A browser or app
 * that was told no does not ask again, so each says where the setting is.
 */
export const UNBLOCK: Record<Where, { where: string; steps: string }> = {
  'home-screen-app': {
    where: 'The Home Screen app on an iPhone or iPad',
    steps: 'Open the Settings app, then Notifications, then Skirl, and turn on Allow Notifications.',
  },
  'dock-app': {
    where: "Skirl in a Mac's Dock (Safari's File → Add to Dock)",
    steps: "This app has its own setting, apart from Safari's: open System Settings, then Notifications, then Skirl, and turn on Allow notifications. Then quit Skirl and open it again.",
  },
  'safari-tab': {
    where: 'Safari on a Mac',
    steps: 'In Safari, open Settings, then Websites, then Notifications, and set this site to Allow. Then reload this page.',
  },
  'browser-tab': {
    where: 'Chrome or Edge, in a tab on a computer',
    steps: 'Click the icon to the left of the address, open Site settings, set Notifications to Allow, then reload this page.',
  },
  firefox: {
    where: 'Firefox on a computer',
    steps: 'Click the icon to the left of the address, clear the blocked notifications permission, then reload this page.',
  },
  'chrome-app': {
    where: 'Chrome, installed as an app on a computer',
    steps: 'At the top right of this window, click ⋮, then App info, then Settings, and turn on Notifications. Then close Skirl and open it again.',
  },
  'edge-app': {
    where: 'Edge, installed as an app on a computer',
    steps: 'Open Skirl in an Edge tab, click the icon to the left of the address, open Site settings, and set Notifications to Allow. Then close Skirl and open it again.',
  },
  'android-chrome': {
    where: 'Chrome on Android, in a tab',
    steps: 'Tap ⋮, then Site controls, then Permissions, then Notifications, and turn them on. Then reload this page.',
  },
  'android-app': {
    where: 'The installed app on Android',
    steps: "Open Android's Settings, then Apps, then Skirl, then Notifications, and allow them. Then close Skirl and open it again.",
  },
  other: {
    where: 'Any other browser',
    steps: "Allow notifications for this site in this browser's settings, then reload this page.",
  },
}

/** How to allow notifications again once they are blocked, where Skirl runs. */
export function unblockSteps(p: Platform, standalone: boolean): string {
  return UNBLOCK[whereRunning(p, standalone)].steps
}
