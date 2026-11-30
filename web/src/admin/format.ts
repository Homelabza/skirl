// SPDX-License-Identifier: AGPL-3.0-only

/** 1.4 MB, 820 KB, 12 B. */
export function bytes(n: number): string {
  if (n < 1024) return `${n} B`
  if (n < 1024 * 1024) return `${Math.round(n / 1024)} KB`
  if (n < 1024 ** 3) return `${(n / 1024 / 1024).toFixed(1)} MB`
  return `${(n / 1024 ** 3).toFixed(2)} GB`
}

export const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`

const DEVICE_WORDS: Record<string, string> = { receiving: 'receiving', waiting: 'waiting', failing: 'not receiving' }

/** "2 receiving, 1 not receiving", or "none". */
export function devicesText(by: Record<string, number> | undefined): string {
  const parts = Object.entries(by ?? {})
    .filter(([, n]) => n > 0)
    .sort(([a], [b]) => Object.keys(DEVICE_WORDS).indexOf(a) - Object.keys(DEVICE_WORDS).indexOf(b))
    .map(([state, n]) => `${n} ${DEVICE_WORDS[state] ?? state}`)
  return parts.length ? parts.join(', ') : 'none'
}

export const sum = (by: Record<string, number> | undefined) => Object.values(by ?? {}).reduce((a, b) => a + b, 0)
