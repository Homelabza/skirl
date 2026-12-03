// SPDX-License-Identifier: AGPL-3.0-only

// docs/specs/RC6.md, section 2, item 3: while the allowance is used up a
// page says it is behind and when it catches up; a first load says it
// loads by itself. No 429 in the server's words reaches a person.

import { renderToStaticMarkup } from 'react-dom/server'
import { MemoryRouter } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { api, ApiError, sendWith } from '../api/client.ts'
import { errorText } from '../lib/errors.ts'
import { LimitLine } from './LimitNotice.tsx'

const line = (waiting: boolean) =>
  renderToStaticMarkup(
    <MemoryRouter>
      <LimitLine waiting={waiting} />
    </MemoryRouter>,
  ).replace(/<[^>]+>/g, '')

beforeEach(() => {
  vi.useFakeTimers({ now: new Date('2026-12-03T10:00:00Z') })
})

afterEach(async () => {
  await vi.advanceTimersByTimeAsync(120_000)
  vi.useRealTimers()
  sendWith((input, init) => fetch(input, init))
})

describe('the request allowance on a page', () => {
  it('is silent while nothing was refused', () => {
    expect(line(false)).toBe('')
  })

  it('says the page is behind and when it catches up, then that it updates slower for a minute', async () => {
    let refuse = 1
    sendWith(async () =>
      refuse-- > 0
        ? new Response('{"code":42901,"http":429,"error":"limit reached: too many requests"}', { status: 429, headers: { 'Retry-After': '2' } })
        : new Response('{}', { status: 200 }),
    )
    const answer = api('/topics')
    await vi.advanceTimersByTimeAsync(10)
    expect(line(false)).toBe('Not up to date: the server is limiting requests for a moment. This page catches up by itself in 2 seconds. Learn more')
    expect(line(true)).toBe('The server is limiting requests for a moment. This page loads by itself in 2 seconds. Learn more')
    await vi.advanceTimersByTimeAsync(2000)
    await answer
    expect(line(false)).toBe('The server was limiting requests a moment ago, so for a minute this page updates every 15 seconds. Learn more')
    await vi.advanceTimersByTimeAsync(60_000)
    expect(line(false)).toBe('')
  })
})

describe('an error a person sees', () => {
  it('never is a 429 as the server words it', () => {
    for (const code of [42901, 42903, 42905, 42909, 42911, 42970, 42980, 42990, 42991, 42999]) {
      const text = errorText(new ApiError(429, code, 'limit reached: something', 7))
      expect(text, String(code)).not.toMatch(/limit reached|429|too many requests/i)
    }
  })

  it('says the server did not answer when it did not', () => {
    expect(errorText(new TypeError('Failed to fetch'))).toBe('The server did not answer. Check the connection and try again.')
    expect(errorText(new ApiError(504, 0, 'Gateway Timeout', null))).toBe('The server did not answer: the proxy in front of it says Gateway Timeout. Try again in a moment.')
    expect(errorText(new ApiError(500, 50001, 'internal server error', null))).toBe('Something failed inside Skirl. Try again; if it happens again, the server’s log says why.')
  })
})
