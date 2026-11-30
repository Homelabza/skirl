// SPDX-License-Identifier: AGPL-3.0-only

// Lengths of time as people write them: "1 minute", "10 minutes", "500 ms",
// "2 hours", "1 day". The same as the server's internal/durations, held to
// the same cases (web/src/api/fixtures/durations.json), so a value reads
// alike in the app, the API and the commands. Values are in milliseconds;
// the arithmetic is in whole nanoseconds, as Go's is.

const NS_PER_MS = 1_000_000n
const MAX_NS = 9_223_372_036_854_775_807n // Go's longest time.Duration

const SECOND = 1_000_000_000n
const MINUTE = 60n * SECOND
const HOUR = 60n * MINUTE
const DAY = 24n * HOUR

/** The units the formatters write, largest first; what is left under a second is written in ms. */
const WRITTEN: [bigint, string, string][] = [
  [DAY, 'day', 'days'],
  [HOUR, 'hour', 'hours'],
  [MINUTE, 'minute', 'minutes'],
  [SECOND, 'second', 'seconds'],
]

/** The names parseDuration reads, with Go's own (ns, us, µs, ms, s, m, h). */
const UNITS: Record<string, bigint> = {}
for (const [size, names] of [
  [1n, ['ns', 'nanosecond', 'nanoseconds']],
  [1000n, ['us', 'µs', 'μs', 'microsecond', 'microseconds']],
  [NS_PER_MS, ['ms', 'msec', 'msecs', 'millisecond', 'milliseconds']],
  [SECOND, ['s', 'sec', 'secs', 'second', 'seconds']],
  [MINUTE, ['m', 'min', 'mins', 'minute', 'minutes']],
  [HOUR, ['h', 'hr', 'hrs', 'hour', 'hours']],
  [DAY, ['d', 'day', 'days']],
  [7n * DAY, ['w', 'week', 'weeks']],
] as const) {
  for (const n of names) UNITS[n] = size
}

const toNs = (ms: number): bigint => {
  const whole = Math.trunc(ms)
  return BigInt(whole) * NS_PER_MS + BigInt(Math.round((ms - whole) * 1e6))
}

const toMs = (ns: bigint): number => Number(ns / NS_PER_MS) + Number(ns % NS_PER_MS) / 1e6

const count = (n: bigint, one: string, many: string) => `${n} ${n === 1n ? one : many}`

function formatNs(ns: bigint): string {
  if (ns < 0n) return `-${formatNs(-ns)}`
  if (ns === 0n) return '0 seconds'
  const parts: string[] = []
  for (const [size, one, many] of WRITTEN) {
    const n = ns / size
    if (n > 0n) {
      parts.push(count(n, one, many))
      ns -= n * size
    }
  }
  if (ns > 0n) {
    const frac = ns % NS_PER_MS
    parts.push(`${ns / NS_PER_MS}${frac === 0n ? '' : `.${String(frac).padStart(6, '0').replace(/0+$/, '')}`} ms`)
  }
  return parts.join(' ')
}

/** ms exactly, largest unit first: "1 minute", "1 hour 30 minutes", "500 ms", "1 second 500 ms"; 0 is "0 seconds". */
export function formatDuration(ms: number): string {
  return formatNs(toNs(ms))
}

/**
 * ms to the second and to its two largest units, for how long something
 * has been running or is left: "4 seconds", "3 minutes 12 seconds",
 * "2 hours 5 minutes", "3 days 4 hours".
 */
export function approxDuration(ms: number): string {
  if (ms < 0) return `-${approxDuration(-ms)}`
  let ns = BigInt(Math.round(ms / 1000)) * SECOND
  for (let i = 0; i < WRITTEN.length; i++) {
    if (ns >= WRITTEN[i][0]) {
      if (i + 1 < WRITTEN.length) ns -= ns % WRITTEN[i + 1][0]
      break
    }
  }
  return formatNs(ns)
}

export const SECOND_MS = 1000
export const MINUTE_MS = 60 * SECOND_MS
export const HOUR_MS = 60 * MINUTE_MS
export const DAY_MS = 24 * HOUR_MS

/**
 * A field that counts whole units (days, hours) as a number: what was
 * typed in that unit, a bare number or a length of time ("168" or "7 days"
 * in hours: 168), or null when it is neither or not a whole number of them.
 */
export function wholeUnits(text: string, unitMs: number): number | null {
  const t = text.trim()
  if (/^[0-9]+$/.test(t)) return Number(t)
  const ms = parseDuration(t)
  return ms !== null && ms % unitMs === 0 ? ms / unitMs : null
}

/**
 * A time as Go writes it ("1m0s", "10m0s", "500ms", "5s", "1h30m") or a
 * short form of it ("10m", "30d"): what Skirl's pages, Help's prose and the
 * commands' output never show; the tests look for it. Code may, where a
 * program reads it (a header's `In: 30m`, `since=10m`) or a template
 * function returns it.
 */
export const GO_STYLE_TIME = /\b\d+(?:\.\d+)?(?:ns|us|µs|μs|ms|s|m|h|d)(?:\d+(?:\.\d+)?(?:ns|us|µs|μs|ms|s|m|h))*\b/

/** How Settings asks for a time it could not read. */
export const DURATION_EXAMPLE = 'a length of time such as 500 ms, 5 seconds, 10 minutes, 2 hours or 1 day'

/**
 * Reads a length of time in ms, or null: one or more amounts, each with its
 * unit, such as "1 minute", "10 minutes", "500 ms", "2 hours", "1 day",
 * "1.5 hours", "1 hour 30 minutes" or "1 hour, and 30 minutes", and Go's
 * "1m0s", "1h30m" and "500ms", with days and weeks ("30d", "2 weeks").
 * Capitals and spaces do not matter, and "0" alone is 0. A number without
 * a unit, a sign, and a time longer than Go can hold are refused.
 */
export function parseDuration(text: string): number | null {
  let rest = text.trim().toLowerCase()
  if (rest === '0') return 0
  let total = 0n
  let parts = 0
  for (;;) {
    if (parts > 0) {
      // Between amounts: spaces, then a comma, "and" or both.
      rest = rest.replace(/^[ \t]+/, '')
      if (rest === '') break
      let sep = false
      if (rest.startsWith(',')) [rest, sep] = [rest.slice(1).replace(/^[ \t]+/, ''), true]
      if (rest.startsWith('and ')) [rest, sep] = [rest.slice(4).replace(/^[ \t]+/, ''), true]
      if (sep && rest === '') return null
    }
    const number = /^[0-9.]*/.exec(rest)![0]
    rest = rest.slice(number.length).replace(/^[ \t]+/, '')
    const name = /^\p{L}*/u.exec(rest)![0]
    const size = Object.hasOwn(UNITS, name) ? UNITS[name] : undefined
    if (size === undefined) return null
    rest = rest.slice(name.length)
    const v = amount(number, size)
    if (v === null || v > MAX_NS - total) return null
    total += v
    parts++
  }
  return parts === 0 ? null : toMs(total)
}

/** number (digits with at most one point, at least one digit) times size, or null. */
function amount(number: string, size: bigint): bigint | null {
  const [whole, frac = '', ...more] = number.split('.')
  if ((whole === '' && frac === '') || more.length > 0) return null
  let v = 0n
  if (whole !== '') {
    const n = BigInt(whole)
    if (n > MAX_NS / size) return null
    v = n * size
  }
  if (frac !== '') {
    // As Go's time.ParseDuration does it: the digits that fit, scaled.
    let f = 0
    let scale = 1
    for (const c of frac.slice(0, 18)) {
      f = f * 10 + Number(c)
      scale *= 10
    }
    const add = BigInt(Math.trunc(f * (Number(size) / scale)))
    if (v > MAX_NS - add) return null
    v += add
  }
  return v
}
