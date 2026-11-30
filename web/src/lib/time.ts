// SPDX-License-Identifier: AGPL-3.0-only

// Message times (docs/specs/M3.md, section 8): clock time for today, the
// weekday for the six days before, the date otherwise. The full timestamp
// goes in title and <time datetime>.

export type TimeLabel = {
  /** What the row shows: "21:52", "Mon" or "24 Nov". */
  label: string
  /** The full local date and time, for the title attribute. */
  full: string
  /** ISO 8601, for <time datetime>. */
  iso: string
}

function dayStart(d: Date): Date {
  return new Date(d.getFullYear(), d.getMonth(), d.getDate())
}

/** Whole calendar days from then to now (0 = today, 1 = yesterday). */
export function daysAgo(then: Date, now: Date): number {
  return Math.round((dayStart(now).getTime() - dayStart(then).getTime()) / 86_400_000)
}

export function formatTime(unix: number, now: Date = new Date(), locale?: string): TimeLabel {
  const d = new Date(unix * 1000)
  const full = new Intl.DateTimeFormat(locale, { dateStyle: 'full', timeStyle: 'medium', hourCycle: 'h23' }).format(d)
  const ago = daysAgo(d, now)
  let label: string
  if (ago <= 0) {
    label = new Intl.DateTimeFormat(locale, { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }).format(d)
  } else if (ago < 7) {
    label = new Intl.DateTimeFormat(locale, { weekday: 'short' }).format(d)
  } else {
    // The time column is narrow: day and month, or month and year.
    const sameYear = d.getFullYear() === now.getFullYear()
    label = new Intl.DateTimeFormat(locale, sameYear ? { day: 'numeric', month: 'short' } : { month: 'short', year: '2-digit' }).format(d)
  }
  return { label, full, iso: d.toISOString() }
}

/** The day group a message belongs to: a stable key and a heading. */
export function dayGroup(unix: number, now: Date = new Date(), locale?: string): { key: string; label: string } {
  const d = new Date(unix * 1000)
  const start = dayStart(d)
  const key = `${start.getFullYear()}-${start.getMonth() + 1}-${start.getDate()}`
  const ago = daysAgo(d, now)
  if (ago <= 0) return { key, label: 'Today' }
  if (ago === 1) return { key, label: 'Yesterday' }
  if (ago < 7) return { key, label: new Intl.DateTimeFormat(locale, { weekday: 'long' }).format(d) }
  const sameYear = d.getFullYear() === now.getFullYear()
  return {
    key,
    label: new Intl.DateTimeFormat(locale, sameYear ? { day: 'numeric', month: 'long' } : { dateStyle: 'long' }).format(d),
  }
}
