// SPDX-License-Identifier: AGPL-3.0-only

// The theme lives in localStorage and on <html data-theme>. /theme.js (in
// public/, loaded before the app) applies it before first paint; the CSP
// forbids inline scripts, so that script is a file. Keep the key in sync.

export type Theme = 'dark' | 'light' | 'system'

export const THEME_KEY = 'skirl.theme'

export function getTheme(): Theme {
  try {
    const t = localStorage.getItem(THEME_KEY)
    if (t === 'dark' || t === 'light') return t
  } catch {
    /* storage blocked: follow the system */
  }
  return 'system'
}

export function setTheme(t: Theme): void {
  try {
    if (t === 'system') localStorage.removeItem(THEME_KEY)
    else localStorage.setItem(THEME_KEY, t)
  } catch {
    /* storage blocked: the choice lasts until reload */
  }
  if (t === 'system') delete document.documentElement.dataset.theme
  else document.documentElement.dataset.theme = t
  window.dispatchEvent(new Event('skirl-theme'))
}
