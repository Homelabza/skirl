// SPDX-License-Identifier: AGPL-3.0-only

// Lock after inactivity, the browser's side (docs/specs/SEC2.md). The
// server decides: it locks a session that went unused for its time and
// refuses it until the password is entered again (40140). The app only
// tells the server when the person uses it, warns a minute before the lock,
// and goes to the sign-in screen when it comes.
//
// - Use is a click, a key or a touch in the app, or opening it (a page
//   load, the tab shown again). It is reported with POST
//   /api/v1/auth/activity at most once a minute, never from a timer of the
//   app's own: background requests and the open stream never count.
// - A minute before the lock a notice offers "Stay signed in", which is use.
// - Tabs of one session are one: a report in any tab moves every tab's
//   lock, and a lock, an unlock or a sign-out in one happens in all
//   (BroadcastChannel; without it each tab finds out from the server).

import type { SessionInfo } from '../api/types.ts'

/** At most one report of use a minute. */
export const REPORT_EVERY = 60_000
/** The warning shows this long before the lock. */
export const WARN_BEFORE = 60_000

export type SessionMessage =
  | { type: 'active'; locks_in?: number }
  | { type: 'locked' }
  | { type: 'unlocked' }
  | { type: 'signed-out' }

/** What the server said: the session as it is now, locked, or no answer. */
export type Answer = SessionInfo | 'locked' | null

export type WatchDeps = {
  now: () => number
  setTimer: (fn: () => void, ms: number) => unknown
  clearTimer: (t: unknown) => void
  /** POST /api/v1/auth/activity. */
  report: () => Promise<Answer>
  /** GET /api/v1/auth/me, its session. */
  check: () => Promise<Answer>
  /** To the other tabs. */
  post: (m: SessionMessage) => void
  warn: (on: boolean) => void
  /** The session is locked, or signed out in another tab: forget what is shown, go to the sign-in screen. */
  ended: (why: 'locked' | 'signed-out') => void
}

/** One tab's watch over its session's lock. */
export class SessionWatch {
  private readonly d: WatchDeps
  private lastReport = Number.NEGATIVE_INFINITY
  private reporting = false
  private pending: unknown
  private warnTimer: unknown
  private lockTimer: unknown
  private warning = false
  private stopped = false

  constructor(deps: WatchDeps) {
    this.d = deps
  }

  /** Starts from what the server last said of the session. */
  start(info: SessionInfo | undefined) {
    if (info) this.apply(info.locks_in)
  }

  stop() {
    this.stopped = true
    this.clearAll()
    if (this.pending !== undefined) this.d.clearTimer(this.pending)
    this.pending = undefined
  }

  /** The person did something: report it, at most once a minute. */
  used() {
    if (this.stopped) return
    const now = this.d.now()
    if (this.warning || now - this.lastReport >= REPORT_EVERY) {
      void this.send()
      return
    }
    if (this.pending === undefined) {
      this.pending = this.d.setTimer(() => {
        this.pending = undefined
        void this.send()
      }, this.lastReport + REPORT_EVERY - now)
    }
  }

  /** "Stay signed in": use, now. */
  stay() {
    if (!this.stopped) void this.send()
  }

  /** A message from another tab of this session. */
  receive(m: SessionMessage) {
    if (this.stopped) return
    if (m.type === 'active') {
      this.lastReport = this.d.now()
      this.apply(m.locks_in)
    } else if (m.type === 'locked' || m.type === 'signed-out') {
      this.end(m.type)
    }
  }

  private async send() {
    if (this.reporting) return
    this.reporting = true
    this.lastReport = this.d.now()
    try {
      this.answered(await this.d.report(), true)
    } finally {
      this.reporting = false
    }
  }

  private answered(a: Answer, share: boolean) {
    if (this.stopped || a === null) return
    if (a === 'locked') {
      this.lock()
      return
    }
    this.apply(a.locks_in)
    if (share) this.d.post({ type: 'active', locks_in: a.locks_in })
  }

  /** Sets the warning and the lock check from "locks in" seconds. */
  private apply(locksIn: number | undefined) {
    this.clearAll()
    this.setWarning(false)
    if (locksIn === undefined || locksIn <= 0) return
    const ms = locksIn * 1000
    const warnIn = ms - WARN_BEFORE
    if (warnIn <= 0) this.setWarning(true)
    else this.warnTimer = this.d.setTimer(() => this.setWarning(true), warnIn)
    this.lockTimer = this.d.setTimer(() => void this.due(), ms)
  }

  /** The lock is due: the server says whether it came (use in another tab may have moved it). */
  private async due() {
    this.lockTimer = undefined
    this.answered(await this.d.check(), false)
  }

  private lock() {
    this.d.post({ type: 'locked' })
    this.end('locked')
  }

  private end(why: 'locked' | 'signed-out') {
    this.stopped = true
    this.clearAll()
    this.setWarning(false)
    this.d.ended(why)
  }

  private setWarning(on: boolean) {
    if (this.warning === on) return
    this.warning = on
    this.d.warn(on)
  }

  private clearAll() {
    if (this.warnTimer !== undefined) this.d.clearTimer(this.warnTimer)
    if (this.lockTimer !== undefined) this.d.clearTimer(this.lockTimer)
    this.warnTimer = undefined
    this.lockTimer = undefined
  }
}

// A sign-out under way in this tab (useSignOut). The requests it cuts
// short answer 401, and the global 401 handler (main.tsx) would otherwise
// race the sign-out's own navigation and send the tab to the sign-in
// screen with a way back (?next=) to the page it was leaving.
let signingOut = false

/** Marks a sign-out under way in this tab, until it reached the sign-in screen. */
export function startSigningOut(): () => void {
  signingOut = true
  return () => {
    signingOut = false
  }
}

/** Whether this tab is signing out: its 401s are expected, not a session lost. */
export function isSigningOut(): boolean {
  return signingOut
}

const CHANNEL = 'skirl-session'

/** Sends a message to the other tabs of this browser. */
export function tellTabs(m: SessionMessage) {
  if (typeof BroadcastChannel !== 'function') return
  try {
    const c = new BroadcastChannel(CHANNEL)
    c.postMessage(m)
    c.close()
  } catch {
    /* no channel: each tab finds out from the server */
  }
}

/** Listens to the other tabs; returns the stop function. */
export function hearTabs(fn: (m: SessionMessage) => void): () => void {
  if (typeof BroadcastChannel !== 'function') return () => {}
  const c = new BroadcastChannel(CHANNEL)
  c.onmessage = (e: MessageEvent) => {
    const m = e.data as SessionMessage | null
    if (m && typeof m === 'object' && typeof m.type === 'string') fn(m)
  }
  return () => c.close()
}
