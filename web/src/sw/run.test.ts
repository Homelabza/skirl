// SPDX-License-Identifier: AGPL-3.0-only

// SEC2, XSS2: an http action is sent only once the reader agreed to its
// method and address, for this press (confirm) or for every button of the
// topic calling that address on this device (an allowance). Neither a page
// nor a notification's button gets round that.

import { describe, expect, it } from 'vitest'
import type { Allowance } from './actions.ts'
import { askPath, onClick, run } from './click.ts'
import { fake, origin, TOKEN } from './fakes.ts'

const ID = 'abcdefghijkl'
const ME = 7
const message = (over: Record<string, unknown> = {}) => ({
  id: ID,
  topic: 'nas',
  actions: [{ id: 'act1', action: 'http', label: 'Acknowledge', url: 'http://192.168.1.20:8080/cgi-bin/factory-reset', method: 'POST', body: 'confirm=yes', ...over }],
})

/** The fake worker with a server answering the message and /auth/me; every other request is the target's. */
function worker(opts: { msg?: unknown; me?: number | null; status?: number } = {}) {
  const f = fake()
  const sent: { url: string; init: RequestInit }[] = []
  f.env.fetch = async (url, init) => {
    if (url === `/api/v1/messages/${ID}`) {
      if (opts.status) return new Response(null, { status: opts.status })
      return Response.json(opts.msg ?? message())
    }
    if (url === '/api/v1/auth/me') return opts.me === null ? new Response(null, { status: 401 }) : Response.json({ id: opts.me ?? ME, username: 'reader' })
    if (url.startsWith('/api/')) return new Response(null, { status: 204 })
    sent.push({ url, init })
    return new Response('ok', { status: 200 })
  }
  f.env.protocol = 'http:'
  const allow = (...list: Allowance[]) => {
    f.allowed.doc = { v: 1, allowed: list }
  }
  return { ...f, sent, allow }
}

const ask = { label: 'Acknowledge', method: 'POST', origin: 'http://192.168.1.20:8080', host: '192.168.1.20:8080', topic: 'nas' }

describe('http actions ask first (XSS2)', () => {
  it('a page asking to run sends nothing and says what it would send', async () => {
    const w = worker()
    const r = await run(w.env, ID, 'act1')
    expect(r).toMatchObject({ ok: false, reason: 'ask', allowed: false, ask })
    expect(w.sent).toEqual([])
    const c = await run(w.env, ID, 'act1', { check: true })
    expect(c).toMatchObject({ ok: false, reason: 'ask', allowed: false, ask })
    expect(w.sent).toEqual([])
  })

  it('sends once the reader confirmed what it sends now, and remembers only when asked to', async () => {
    const w = worker()
    expect(await run(w.env, ID, 'act1', { confirm: { method: 'POST', origin: ask.origin } })).toMatchObject({ ok: true, status: 200 })
    expect(w.sent.map((s) => [s.url, s.init.method, s.init.body])).toEqual([['http://192.168.1.20:8080/cgi-bin/factory-reset', 'POST', 'confirm=yes']])
    expect(w.allowed.doc).toBeNull()
    // Confirmed once is not allowed for ever.
    expect(await run(w.env, ID, 'act1')).toMatchObject({ reason: 'ask' })
    expect(w.sent).toHaveLength(1)

    expect(await run(w.env, ID, 'act1', { confirm: { method: 'POST', origin: ask.origin, remember: true } })).toMatchObject({ ok: true })
    expect(w.allowed.doc).toMatchObject({ v: 1, allowed: [{ user: ME, topic: 'nas', origin: ask.origin }] })
    // Allowed: a press sends without asking; a check says so and sends nothing.
    expect(await run(w.env, ID, 'act1', { check: true })).toMatchObject({ reason: 'ask', allowed: true })
    expect(w.sent).toHaveLength(2)
    expect(await run(w.env, ID, 'act1')).toMatchObject({ ok: true })
    expect(w.sent).toHaveLength(3)
  })

  it('a confirmation that no longer matches what would be sent sends nothing', async () => {
    for (const confirm of [
      { method: 'GET', origin: ask.origin },
      { method: 'POST', origin: 'http://192.168.1.20' },
      { method: 'POST', origin: 'https://192.168.1.20:8080' },
      { method: 'post', origin: ask.origin },
      { method: 'POST', origin: `${ask.origin}/` },
    ]) {
      const w = worker()
      expect(await run(w.env, ID, 'act1', { confirm }), JSON.stringify(confirm)).toMatchObject({ reason: 'ask', allowed: false, ask })
      expect(w.sent).toEqual([])
    }
  })

  it('an allowance is for one person, one topic and one address', async () => {
    const at = 1
    for (const other of [
      { user: ME + 1, topic: 'nas', origin: ask.origin, at },
      { user: ME, topic: 'other', origin: ask.origin, at },
      { user: ME, topic: 'nas', origin: 'http://192.168.1.20:8081', at },
      { user: ME, topic: 'nas', origin: 'https://192.168.1.20:8080', at },
      { user: ME, topic: 'nas', origin: 'http://192.168.1.21:8080', at },
    ]) {
      const w = worker()
      w.allow(other)
      expect(await run(w.env, ID, 'act1'), JSON.stringify(other)).toMatchObject({ reason: 'ask', allowed: false })
      expect(w.sent).toEqual([])
    }
    // Topic names do not care about capitals, as topics do not.
    const w = worker()
    w.allow({ user: ME, topic: 'NAS', origin: ask.origin, at })
    expect(await run(w.env, ID, 'act1')).toMatchObject({ ok: true })
  })

  it('without knowing who is signed in, or without Cache Storage, every press asks', async () => {
    const w = worker({ me: null })
    w.allow({ user: ME, topic: 'nas', origin: ask.origin, at: 1 })
    expect(await run(w.env, ID, 'act1')).toMatchObject({ reason: 'ask', allowed: false })
    const v = worker()
    v.env.allowances = undefined
    expect(await run(v.env, ID, 'act1')).toMatchObject({ reason: 'ask', allowed: false })
    expect(await run(v.env, ID, 'act1', { confirm: { method: 'POST', origin: ask.origin, remember: true } })).toMatchObject({ ok: true })
    expect(await run(v.env, ID, 'act1')).toMatchObject({ reason: 'ask' })
    expect(v.sent).toHaveLength(1)
    for (const doc of ['x', { allowed: 'x' }, { allowed: [{ user: '7', topic: 'nas', origin: ask.origin, at: 1 }] }, { allowed: [null, 3] }]) {
      const u = worker()
      u.allowed.doc = doc
      expect(await run(u.env, ID, 'act1'), JSON.stringify(doc)).toMatchObject({ reason: 'ask' })
    }
  })

  it('a redirect is not followed: it would go to an address nobody agreed to', async () => {
    const w = worker()
    const inner = w.env.fetch!
    w.env.fetch = async (url, init) => {
      const res = await inner(url, init)
      if (url.startsWith('/api/')) return res
      expect(init.redirect).toBe('manual')
      return { type: 'opaqueredirect', ok: false, status: 0 } as Response
    }
    expect(await run(w.env, ID, 'act1', { confirm: { method: 'POST', origin: ask.origin } })).toMatchObject({
      ok: false,
      reason: 'redirect',
      text: 'Not followed: the address redirected it elsewhere.',
    })
  })

  it('what the browser refuses anyway is said, not asked', async () => {
    const w = worker({ msg: message({ url: 'javascript:alert(1)' }) })
    expect(await run(w.env, ID, 'act1')).toMatchObject({ reason: 'invalid' })
    const m = worker({ msg: message() })
    m.env.protocol = 'https:'
    expect(await run(m.env, ID, 'act1', { confirm: { method: 'POST', origin: ask.origin } })).toMatchObject({ reason: 'mixed' })
    expect([...w.sent, ...m.sent]).toEqual([])
  })
})

describe("a notification's http button (XSS2)", () => {
  const clicked = { tag: `t3:${ID}`, data: { id: ID, url: `${origin}/m/${ID}`, receipt: TOKEN, actions: [{ action: 'a0', label: 'Acknowledge', run: 'act1' }] }, close: () => undefined }

  it('not allowed on this device: sends nothing and opens the message in the app, asking', async () => {
    const w = worker()
    await onClick(clicked, 'a0', w.env)
    expect(w.sent).toEqual([])
    expect(w.opened).toEqual([`${origin}${askPath(ID, 'act1')}`])
    expect(askPath(ID, 'act1')).toBe(`/m/${ID}?action=act1`)
    // An app window open: it is told to go there instead.
    const sent: unknown[] = []
    w.env.clients!.matchAll = async () => [{ url: `${origin}/inbox`, postMessage: (m) => sent.push(m), focus: async () => undefined }]
    await onClick(clicked, 'a0', w.env)
    expect(sent).toEqual([{ type: 'skirl-navigate', path: askPath(ID, 'act1') }])
    expect(w.sent).toEqual([])
    expect(w.shown).toEqual([])
  })

  it('signed out: opens the app there too, which signs in first', async () => {
    const w = worker({ status: 401 })
    await onClick(clicked, 'a0', w.env)
    expect(w.opened).toEqual([`${origin}${askPath(ID, 'act1')}`])
    expect(w.shown).toEqual([])
  })

  it('allowed for this topic and address: sends it, and says only a failure', async () => {
    const w = worker()
    w.allow({ user: ME, topic: 'nas', origin: ask.origin, at: 1 })
    await onClick(clicked, 'a0', w.env)
    expect(w.sent.map((s) => s.url)).toEqual(['http://192.168.1.20:8080/cgi-bin/factory-reset'])
    expect(w.opened).toEqual([])
    expect(w.shown).toEqual([])
  })
})
