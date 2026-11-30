// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from 'vitest'
import { guardBackForward, markSignedOut, SIGNED_OUT_KEY, signOutMark } from './forget.ts'

function memory() {
  const m = new Map<string, string>()
  return {
    getItem: (k: string) => m.get(k) ?? null,
    setItem: (k: string, v: string) => void m.set(k, v),
  }
}

/** A window that the test hides and shows, and how often the guard left. */
function page(mark: () => string | null | undefined) {
  const on = new Map<string, (e: Event) => void>()
  const win = { addEventListener: (type: string, fn: (e: Event) => void) => void on.set(type, fn) } as unknown as Window
  let left = 0
  guardBackForward(win, () => left++, mark)
  const fire = (type: string, persisted: boolean) => on.get(type)?.({ persisted } as unknown as Event)
  return {
    hide: (persisted = true) => fire('pagehide', persisted),
    show: (persisted = true) => fire('pageshow', persisted),
    left: () => left,
  }
}

describe('the sign-out mark', () => {
  it('is kept where pages of every tab read it', () => {
    const s = memory()
    expect(signOutMark(s)).toBeNull()
    markSignedOut(s, 1234)
    expect(s.getItem(SIGNED_OUT_KEY)).toBe('1234')
    expect(signOutMark(s)).toBe('1234')
  })

  it('is unknown when storage cannot be read, and marking never throws', () => {
    const broken = {
      getItem: () => {
        throw new Error('blocked')
      },
      setItem: () => {
        throw new Error('blocked')
      },
    }
    expect(signOutMark(broken)).toBeUndefined()
    expect(() => markSignedOut(broken)).not.toThrow()
  })
})

// SEC3 A1 (DEV2 without Clear-Site-Data): a page frozen in the
// back/forward cache is not brought back after a sign-out.
describe('a page brought back from the back/forward cache', () => {
  it('stays when nobody signed out while it was away', () => {
    const s = memory()
    const p = page(() => signOutMark(s))
    p.hide()
    p.show()
    expect(p.left()).toBe(0)
  })

  it('goes to the sign-in screen after a sign-out here or in another tab', () => {
    const s = memory()
    markSignedOut(s, 1)
    const p = page(() => signOutMark(s))
    p.hide()
    markSignedOut(s, 2)
    p.show()
    expect(p.left()).toBe(1)
  })

  it('goes there too when storage cannot say', () => {
    const p = page(() => undefined)
    p.hide()
    p.show()
    expect(p.left()).toBe(1)
  })

  it('is not a page loaded afresh', () => {
    const s = memory()
    const p = page(() => signOutMark(s))
    p.hide(false)
    markSignedOut(s, 3)
    p.show(false)
    expect(p.left()).toBe(0)
  })
})
