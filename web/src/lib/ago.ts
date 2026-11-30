// SPDX-License-Identifier: AGPL-3.0-only

/** "just now", "4 min ago", "3 h ago", "yesterday", or the date. */
export function ago(unix: number, now: Date = new Date()): string {
  const s = Math.max(0, Math.round(now.getTime() / 1000 - unix))
  if (s < 45) return 'just now'
  if (s < 3600) return `${Math.max(1, Math.round(s / 60))} min ago`
  if (s < 86_400) return `${Math.round(s / 3600)} h ago`
  if (s < 2 * 86_400) return 'yesterday'
  return new Intl.DateTimeFormat(undefined, { day: 'numeric', month: 'short' }).format(new Date(unix * 1000))
}
