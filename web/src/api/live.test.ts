// SPDX-License-Identifier: AGPL-3.0-only

import { QueryClient } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AFFECTS, applyChange, HIDDEN_FOR, POLL_EVERY, pollWhileDown, refetchAfterHidden } from './live.ts'

function client() {
  const qc = new QueryClient()
  const asked: unknown[][] = []
  vi.spyOn(qc, 'invalidateQueries').mockImplementation(async (f) => {
    asked.push((f?.queryKey ?? ['*']) as unknown[])
  })
  return { qc, asked }
}

afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

describe('a changed event', () => {
  it('refetches the lists that show it', () => {
    const { qc, asked } = client()
    applyChange(qc, { what: 'tokens' })
    expect(asked).toEqual([['tokens'], ['admin', 'tokens']])
  })

  it("narrows a topic's own lists to that topic", () => {
    const { qc, asked } = client()
    applyChange(qc, { what: 'access', topic: 'Ops' })
    expect(asked).toEqual([['access', 'ops'], ['topic']])
  })

  it('ignores what it does not know', () => {
    const { qc, asked } = client()
    applyChange(qc, { what: 'something-new' })
    expect(asked).toEqual([])
  })

  // RC1: Diagnostics' cards, Overview's line and the Admin count come from
  // the server checks' answer, which counts the device list and the
  // deliveries as they are now: it is refetched with them.
  it('refetches the server checks with the lists they count', () => {
    for (const what of ['people', 'devices', 'deliveries', 'messages', 'settings']) {
      const { qc, asked } = client()
      applyChange(qc, { what })
      expect(asked, what).toContainEqual(['admin', 'diagnostics'])
    }
  })

  // Every name the server sends (internal/api/live.go) has lists here.
  it('knows every change the server announces', () => {
    for (const what of ['people', 'tokens', 'devices', 'deliveries', 'topics', 'access', 'scheduled', 'messages', 'templates', 'settings', 'quiet', 'diagnostics']) {
      expect(AFFECTS[what]?.length, what).toBeGreaterThan(0)
    }
  })
})

describe('while the stream is down', () => {
  it('polls what is on screen every 30 s, and stops when it is back', () => {
    vi.useFakeTimers()
    const { qc, asked } = client()
    const poll = pollWhileDown(qc)
    poll.start()
    poll.start() // a second error does not start a second timer
    vi.advanceTimersByTime(POLL_EVERY * 2)
    expect(asked).toHaveLength(2)
    poll.stop()
    vi.advanceTimersByTime(POLL_EVERY * 3)
    expect(asked).toHaveLength(2)
  })
})

describe('a tab shown again', () => {
  function fakeDocument() {
    const doc = new EventTarget() as EventTarget & { visibilityState: string }
    doc.visibilityState = 'visible'
    vi.stubGlobal('document', doc)
    return (state: string) => {
      doc.visibilityState = state
      doc.dispatchEvent(new Event('visibilitychange'))
    }
  }

  it('refetches after more than a minute hidden, not after less', () => {
    const show = fakeDocument()
    let now = 0
    const { qc, asked } = client()
    const remove = refetchAfterHidden(qc, () => now)
    show('hidden')
    now += HIDDEN_FOR - 1000
    show('visible')
    expect(asked).toHaveLength(0)
    show('hidden')
    now += HIDDEN_FOR + 1000
    show('visible')
    expect(asked).toHaveLength(1)
    remove()
    show('hidden')
    now += HIDDEN_FOR * 2
    show('visible')
    expect(asked).toHaveLength(1)
  })
})
