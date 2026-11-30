// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from 'vitest'
import type { SessionInfo } from '../api/types.ts'
import { type Answer, REPORT_EVERY, type SessionMessage, SessionWatch, WARN_BEFORE } from './lock.ts'

/** A clock and timers the test moves by hand, and what the watch did. */
function world(lockAfter = 900) {
  let now = 0
  let next = 1
  const timers = new Map<number, { at: number; fn: () => void }>()
  const log: string[] = []
  const posted: SessionMessage[] = []
  let locked = false
  // The server: the session locks lockAfter seconds after the last report.
  let lastUse = 0
  const answer = (): Answer => {
    if (lockAfter === 0) return { kind: 'installed', lock_after: 0, server_lock_after: 0, own_lock_after: 0 }
    const left = lastUse + lockAfter * 1000 - now
    return left <= 0 ? 'locked' : info(Math.round(left / 1000))
  }
  const info = (locks_in: number): SessionInfo => ({ kind: 'browser', lock_after: lockAfter, locks_in, server_lock_after: lockAfter, own_lock_after: 0 })
  const w = new SessionWatch({
    now: () => now,
    setTimer: (fn, ms) => {
      const id = next++
      timers.set(id, { at: now + ms, fn })
      return id
    },
    clearTimer: (t) => timers.delete(t as number),
    report: async () => {
      log.push(`report@${now / 1000}`)
      if (answer() === 'locked') return 'locked'
      lastUse = now
      return answer()
    },
    check: async () => {
      log.push(`check@${now / 1000}`)
      return answer()
    },
    post: (m) => posted.push(m),
    warn: (on) => log.push(`warn ${on}@${now / 1000}`),
    ended: (why) => {
      locked = true
      log.push(`${why}@${now / 1000}`)
    },
  })
  /** Moves the clock, running the timers that fall due (and their awaits). */
  const advance = async (ms: number) => {
    const until = now + ms
    for (;;) {
      const due = [...timers.entries()].filter(([, t]) => t.at <= until).sort((a, b) => a[1].at - b[1].at)[0]
      if (!due) break
      timers.delete(due[0])
      now = due[1].at
      due[1].fn()
      for (let i = 0; i < 5; i++) await Promise.resolve()
    }
    now = until
  }
  const flush = async () => {
    for (let i = 0; i < 5; i++) await Promise.resolve()
  }
  return { w, log, posted, advance, flush, info, isLocked: () => locked, use: (at: number) => (lastUse = at) }
}

describe('the lock after inactivity, in the browser', () => {
  it('warns a minute before, then the server locks it', async () => {
    const t = world()
    t.w.start(t.info(900))
    await t.advance(900_000 - WARN_BEFORE)
    expect(t.log).toEqual([`warn true@${(900_000 - WARN_BEFORE) / 1000}`])
    await t.advance(WARN_BEFORE)
    expect(t.log.slice(1)).toEqual(['check@900', 'warn false@900', 'locked@900'])
    expect(t.posted).toEqual([{ type: 'locked' }])
    expect(t.isLocked()).toBe(true)
  })

  it('reports use at most once a minute, and only use', async () => {
    const t = world()
    t.w.start(t.info(900))
    t.w.used() // opening it
    await t.flush()
    for (let i = 0; i < 10; i++) {
      await t.advance(5_000)
      t.w.used() // a click every 5 seconds
    }
    await t.advance(REPORT_EVERY)
    const reports = t.log.filter((l) => l.startsWith('report'))
    expect(reports).toEqual(['report@0', 'report@60'])
    // Nothing more without use, however long: the lock comes.
    await t.advance(900_000)
    expect(t.isLocked()).toBe(true)
    expect(t.log.filter((l) => l.startsWith('report'))).toEqual(['report@0', 'report@60'])
  })

  it('"Stay signed in" reports at once, and the warning goes', async () => {
    const t = world()
    t.w.start(t.info(900))
    t.w.used()
    await t.flush()
    await t.advance(850_000)
    expect(t.log).toContain('warn true@840')
    t.w.stay()
    await t.flush()
    expect(t.log).toContain('report@850')
    expect(t.log.slice(-2), t.log.join(' ')).toEqual(['report@850', 'warn false@850'])
    expect(t.posted).toContainEqual({ type: 'active', locks_in: 900 })
    await t.advance(800_000)
    expect(t.isLocked()).toBe(false)
  })

  it('use in another tab moves this tab’s lock; a lock there locks here', async () => {
    const t = world()
    t.w.start(t.info(900))
    await t.advance(600_000)
    t.use(600_000) // the other tab reported use
    t.w.receive({ type: 'active', locks_in: 900 })
    await t.advance(890_000)
    expect(t.isLocked()).toBe(false)
    expect(t.log.filter((l) => l.startsWith('report'))).toEqual([]) // nothing sent from here
    t.w.receive({ type: 'locked' })
    expect(t.isLocked()).toBe(true)
    expect(t.posted).toEqual([]) // not sent on again
  })

  it('checks with the server when the lock is due: use elsewhere it did not hear of still counts', async () => {
    const t = world()
    t.w.start(t.info(900))
    t.use(300_000) // use reported by a tab whose message never came
    await t.advance(900_000)
    expect(t.log).toContain('check@900')
    expect(t.isLocked()).toBe(false)
    await t.advance(300_000)
    expect(t.isLocked()).toBe(true)
  })

  it('never locks a session without a lock time, but still reports use', async () => {
    const t = world(0)
    t.w.start({ kind: 'installed', lock_after: 0, server_lock_after: 900, own_lock_after: 0 })
    await t.advance(30 * 24 * 3600_000)
    expect(t.log).toEqual([])
    t.w.used()
    await t.flush()
    expect(t.log).toEqual(['report@2592000'])
  })

  it('a sign-out in another tab ends this one', async () => {
    const t = world()
    t.w.start(t.info(900))
    t.w.receive({ type: 'signed-out' })
    expect(t.log).toEqual(['signed-out@0'])
  })
})
