// SPDX-License-Identifier: AGPL-3.0-only

// Small per-browser choices (a dismissed banner, a hidden guide), kept in
// localStorage. Storage can be blocked; then the choice lasts until reload.

export function readFlag(key: string): boolean {
  try {
    return localStorage.getItem(key) === '1'
  } catch {
    return false
  }
}

export function setFlag(key: string, on: boolean) {
  try {
    if (on) localStorage.setItem(key, '1')
    else localStorage.removeItem(key)
  } catch {
    /* storage blocked */
  }
}
