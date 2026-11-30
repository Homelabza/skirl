// SPDX-License-Identifier: AGPL-3.0-only
// Applies the saved theme before the first paint. A file, not an inline
// script: the Content-Security-Policy allows scripts from this origin only.
// Keep the key in sync with src/lib/theme.ts.
try {
  var t = localStorage.getItem('skirl.theme')
  if (t === 'dark' || t === 'light') document.documentElement.setAttribute('data-theme', t)
} catch {
  /* storage blocked: follow the system */
}
