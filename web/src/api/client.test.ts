// SPDX-License-Identifier: AGPL-3.0-only

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { api, limitedUntil, safeNext, sendWith } from './client.ts'

const origin = 'https://skirl.example.com'

describe('safeNext', () => {
  it('keeps paths inside the app', () => {
    expect(safeNext('/topics/alerts?filter=unread', origin)).toBe('/topics/alerts?filter=unread')
    expect(safeNext('/m/wze9zgqK41Ab', origin)).toBe('/m/wze9zgqK41Ab')
    expect(safeNext('/search?q=a%20b#x', origin)).toBe('/search?q=a%20b#x')
  })

  it('returns an admin to the wizard after signing in', () => {
    expect(safeNext('/setup?step=2', origin)).toBe('/setup?step=2')
  })

  it('sends everything else to the inbox', () => {
    for (const bad of [
      null,
      '',
      'inbox',
      'https://evil.example/',
      '//evil.example/',
      '/\\\\evil.example/',
      '/\\tevil.example',
      '/\t/evil.example/',
      '/\n/evil.example/',
      'javascript:alert(1)',
      '/login',
      '/login?next=/inbox',
    ]) {
      expect(safeNext(bad, origin), String(bad)).toBe('/inbox')
    }
  })
})

// docs/specs/RC6.md, section 2, item 2: a 429 is never asked again at once.
describe('the request gate', () => {
  const refused = (seconds: number, code = 42901) =>
    new Response(JSON.stringify({ code, http: 429, error: 'limit reached: too many requests' }), { status: 429, headers: { 'Retry-After': String(seconds) } })

  /** A server that refuses the first n requests with Retry-After seconds; sent lists what reached it, and when. */
  function server(n: number, seconds: number, code = 42901) {
    const sent: { t: number; path: string; method: string }[] = []
    sendWith(async (url, init) => {
      sent.push({ t: Date.now(), path: url.replace('/api/v1', ''), method: init.method ?? 'GET' })
      if (n-- > 0) return refused(seconds, code)
      return new Response(JSON.stringify({ path: url }), { status: 200 })
    })
    return sent
  }

  beforeEach(() => {
    vi.useFakeTimers({ now: new Date('2026-12-03T10:00:00Z') })
  })
  afterEach(async () => {
    await vi.advanceTimersByTimeAsync(120_000)
    vi.useRealTimers()
    sendWith((input, init) => fetch(input, init))
  })

  it('waits what Retry-After says, then asks again; the caller never sees the 429', async () => {
    const sent = server(1, 2)
    const answer = api<{ path: string }>('/topics')
    await vi.advanceTimersByTimeAsync(1999)
    expect(sent).toHaveLength(1)
    expect(limitedUntil()).toBeGreaterThan(0)
    await vi.advanceTimersByTimeAsync(1)
    await expect(answer).resolves.toEqual({ path: '/api/v1/topics' })
    expect(sent.map((s) => s.t - sent[0].t)).toEqual([0, 2000])
    expect(limitedUntil()).toBe(0)
  })

  it('holds every request while closed; they go in the order they came, a refused one in its place', async () => {
    const sent = server(1, 1)
    const first = api('/admin/devices')
    await vi.advanceTimersByTimeAsync(10)
    const save = api('/topics/ops', { method: 'PATCH', body: { display_name: 'Ops' } })
    const open = api('/topics')
    await vi.advanceTimersByTimeAsync(500)
    expect(sent.map((s) => s.path)).toEqual(['/admin/devices'])
    await vi.advanceTimersByTimeAsync(1000)
    await Promise.all([first, save, open])
    expect(sent.map((s) => `${s.method} ${s.path}`)).toEqual(['GET /admin/devices', 'GET /admin/devices', 'PATCH /topics/ops', 'GET /topics'])
  })

  it('lets a request that is no longer wanted leave the line', async () => {
    const sent = server(1, 5)
    void api('/admin/devices').catch(() => {})
    await vi.advanceTimersByTimeAsync(10)
    const gone = new AbortController()
    const left = api('/topics', { signal: gone.signal })
    gone.abort()
    await expect(left).rejects.toThrow()
    await vi.advanceTimersByTimeAsync(6000)
    expect(sent.map((s) => s.path)).toEqual(['/admin/devices', '/admin/devices'])
  })

  it('leaves a long wait (a limit of its own) and other 429s to the caller, and stays open', async () => {
    server(1, 600)
    await expect(api('/topics/ops/access/x', { method: 'PUT' })).rejects.toMatchObject({ status: 429, code: 42901, retryAfter: 600 })
    expect(limitedUntil()).toBe(0)
    server(1, 30, 42909)
    await expect(api('/auth/login', { method: 'POST', allow401: true })).rejects.toMatchObject({ code: 42909 })
    expect(limitedUntil()).toBe(0)
  })
})
