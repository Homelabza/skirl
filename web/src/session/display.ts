// SPDX-License-Identifier: AGPL-3.0-only

// How the app runs, as the server is told when a session is made
// (X-Skirl-Display; docs/specs/SEC2.md): "standalone" in the installed
// app (the Home Screen app on iPhone and iPad, the installed app on
// Android and desktop), "browser" in a tab. A session made in the
// installed app never locks and has no absolute limit.
//
// Safari's Home Screen apps report navigator.standalone; the others the
// display-mode media query, whose value follows the manifest's "display"
// (an iOS release reported fullscreen for a standalone manifest, so every
// app-like mode counts).

const APP_MODES = ['standalone', 'fullscreen', 'minimal-ui', 'window-controls-overlay']

export function displayMode(): 'standalone' | 'browser' {
  if (typeof window === 'undefined') return 'browser'
  const nav = navigator as Navigator & { standalone?: boolean }
  if (nav.standalone === true) return 'standalone'
  if (typeof window.matchMedia !== 'function') return 'browser'
  return APP_MODES.some((m) => window.matchMedia(`(display-mode: ${m})`).matches) ? 'standalone' : 'browser'
}
