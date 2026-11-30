// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from 'vitest'
import { closedBy, engineOf, matches, type Note, noteOf, parseWithdrawal, planWithdrawal, type Withdrawn, withdrawnLine } from './withdraw.ts'

const deleted: Withdrawn = { tag: 't3:backup', time: 200, why: 'deleted' }
const note = (tag: string, time = 100): Note => ({ tag, time })

describe('parseWithdrawal', () => {
  it("reads Skirl's withdrawal, and nothing else", () => {
    expect(parseWithdrawal(JSON.stringify({ skirl: { v: 1, withdraw: [deleted] } }))).toEqual([deleted])
    expect(parseWithdrawal(JSON.stringify({ skirl: { v: 1, withdraw: [{ tag: 'x', time: 1, why: 'deleted' }] } }))).toEqual([])
    for (const text of [null, '', 'not json', '[]', JSON.stringify({ skirl: { withdraw: [deleted] } }), JSON.stringify({ web_push: 8030, notification: { title: 'x' } })]) {
      expect(parseWithdrawal(text)).toBeNull()
    }
  })
})

describe('noteOf', () => {
  it('reads what the worker stored, or what a declarative push carried', () => {
    expect(noteOf('t3:x', { id: 'abcdefghijkl', time: 5, url: '/m/x' })).toEqual(note('t3:x', 5))
    expect(noteOf('t3:x', { skirl: { v: 1, id: 'abcdefghijkl', time: 6 } })).toEqual(note('t3:x', 6))
    // An older worker stored no time.
    expect(noteOf('backup', { id: 'abcdefghijkl' })).toEqual(note('backup', 0))
    expect(noteOf('test-1', null)).toEqual(note('test-1', 0))
  })
})

describe('matches', () => {
  it('finds the notification by its tag, or by the tag an older worker gave it', () => {
    expect(matches(note('t3:backup'), deleted)).toBe(true)
    expect(matches(note('backup', 0), deleted)).toBe(true)
    expect(matches(note('t4:backup'), deleted)).toBe(false) // another topic's
    expect(matches(note('t3:backup2'), deleted)).toBe(false)
    expect(matches(note('t3:backup-action'), deleted)).toBe(false)
  })

  it('leaves one of a version sent after it', () => {
    expect(matches(note('t3:backup', 200), deleted)).toBe(true)
    expect(matches(note('t3:backup', 201), deleted)).toBe(false)
  })
})

describe('engineOf', () => {
  it('knows Chromium and Firefox, and nothing on an iPhone or iPad', () => {
    const ua = {
      chromium: [
        'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Safari/537.36',
        'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Safari/537.36 Edg/142.0.0.0',
        'Mozilla/5.0 (Linux; Android 14; SM-S918B) AppleWebKit/537.36 (KHTML, like Gecko) SamsungBrowser/28.0 Chrome/130.0.0.0 Mobile Safari/537.36',
      ],
      firefox: ['Mozilla/5.0 (X11; Linux x86_64; rv:145.0) Gecko/20100101 Firefox/145.0'],
      'firefox-android': ['Mozilla/5.0 (Android 15; Mobile; rv:145.0) Gecko/145.0 Firefox/145.0'],
      other: [
        'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.0 Safari/605.1.15',
        'Mozilla/5.0 (iPhone; CPU iPhone OS 26_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) CriOS/142.0.0.0 Mobile/15E148 Safari/604.1',
        'Mozilla/5.0 (iPhone; CPU iPhone OS 26_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) FxiOS/145.0 Mobile/15E148 Safari/605.1.15',
        '',
      ],
    }
    for (const [engine, list] of Object.entries(ua)) for (const u of list) expect(engineOf(u), u).toBe(engine)
  })
})

describe('planWithdrawal', () => {
  const other = note('t3:other')
  it('closes it when something else of Skirl stays showing, or a window of it is in view', () => {
    expect(planWithdrawal([other, note('t3:backup')], [deleted], 'chromium', false)).toEqual({ close: [1], replace: null })
    expect(planWithdrawal([note('t3:backup')], [deleted], 'chromium', true)).toEqual({ close: [0], replace: null })
  })

  it('on Chromium, alone and out of view, keeps one in place with the line instead', () => {
    expect(planWithdrawal([note('t3:backup')], [deleted], 'chromium', false)).toEqual({ close: [], replace: { index: 0, why: 'deleted' } })
    // A notification from before the upgrade and one after: one line, not two.
    expect(planWithdrawal([note('backup', 0), note('t3:backup')], [deleted], 'chromium', false)).toEqual({ close: [1], replace: { index: 0, why: 'deleted' } })
    expect(planWithdrawal([note('t3:backup')], [deleted], 'other', false).replace).not.toBeNull()
  })

  it('on Firefox on a computer, as on Chromium: closing the last one would spend its quota', () => {
    expect(planWithdrawal([note('t3:backup')], [deleted], 'firefox', false)).toEqual({ close: [], replace: { index: 0, why: 'deleted' } })
    expect(planWithdrawal([note('t3:backup')], [deleted], 'firefox', true)).toEqual({ close: [0], replace: null })
  })

  it('on Firefox on Android, closes it regardless: no quota there', () => {
    expect(planWithdrawal([note('t3:backup')], [deleted], 'firefox-android', false)).toEqual({ close: [0], replace: null })
  })

  it('does nothing when none is showing: no new notification', () => {
    expect(planWithdrawal([], [deleted], 'chromium', false)).toEqual({ close: [], replace: null })
    expect(planWithdrawal([other], [deleted], 'chromium', false)).toEqual({ close: [], replace: null })
    expect(planWithdrawal([note('t3:backup', 300)], [deleted], 'chromium', false)).toEqual({ close: [], replace: null })
  })

  it('says why in the line', () => {
    const cleared: Withdrawn = { ...deleted, why: 'cleared' }
    expect(planWithdrawal([note('t3:backup')], [cleared], 'chromium', false).replace?.why).toBe('cleared')
    expect(withdrawnLine('deleted')).toBe('This message was deleted.')
    expect(withdrawnLine('cleared')).toBe('This message was marked read.')
  })
})

describe('closedBy', () => {
  it('closes the withdrawn ones as a new notification shows, never the new one', () => {
    const shown = [note('t3:backup'), note('t3:new', 300), note('backup', 0), note('t3:other')]
    expect(closedBy(shown, [deleted], 't3:new')).toEqual([0, 2])
    expect(closedBy(shown, [deleted], 't3:backup')).toEqual([2])
    expect(closedBy(shown, [], 't3:new')).toEqual([])
  })
})
