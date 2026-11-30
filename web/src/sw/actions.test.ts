// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from 'vitest'
import { askOf, confirmOf, confirms, failureText, isAllowed, isRunRequest, MAX_ALLOWANCES, plan, readAllowances, withAllowance } from './actions.ts'

describe('http actions', () => {
  const a = { id: 'a1', action: 'http', label: 'Open door' }

  it('makes the request as given, POST by default, without cookies or referrer', () => {
    const p = plan({ ...a, url: 'https://door.example/open', headers: { Authorization: 'Bearer x', Bad: 5 }, body: 'open' }, 'https:')
    if ('fail' in p) throw new Error(p.fail)
    expect(p.url).toBe('https://door.example/open')
    expect(p.init).toMatchObject({ method: 'POST', headers: { Authorization: 'Bearer x' }, body: 'open', mode: 'cors', credentials: 'omit', referrerPolicy: 'no-referrer', redirect: 'manual' })
    const g = plan({ ...a, url: 'http://10.0.0.5/x', method: 'get', body: 'ignored' }, 'http:')
    if ('fail' in g) throw new Error(g.fail)
    expect(g.init.method).toBe('GET')
    expect(g.init.body).toBeUndefined()
  })

  it('refuses what a browser would refuse, or what is no web address', () => {
    expect(plan({ ...a, url: 'http://10.0.0.5/x' }, 'https:')).toEqual({ fail: 'mixed' })
    for (const url of ['javascript:alert(1)', 'ftp://x.example/', 'not a url', '', 'https://']) expect(plan({ ...a, url }, 'https:')).toEqual({ fail: 'invalid' })
  })

  it('says what failed, naming CORS and mixed content', () => {
    // CORS hides the answer; it does not stop a simple request (XSS2).
    expect(failureText({ reason: 'network' }, 'https://skirl.example')).toBe(
      'No answer this browser may read: the address cannot be reached from here, or does not allow requests from https://skirl.example (CORS). It may still have got the request.',
    )
    expect(failureText({ reason: 'mixed' }, '')).toContain('HTTPS cannot call a plain-HTTP address')
    expect(failureText({ reason: 'status', status: 503 }, '')).toBe('Failed: the address answered 503.')
  })

  // SEC2, XSS2: what the reader agrees to, and what is kept.
  it('asks with the method and the address, scheme and port included', () => {
    const p = plan({ ...a, url: 'http://10.0.0.5:8080/cgi-bin/reset?x=1', method: 'put' }, 'http:')
    if ('fail' in p) throw new Error(p.fail)
    const ask = askOf(p, 'Reset', 'nas')
    expect(ask).toEqual({ label: 'Reset', method: 'PUT', origin: 'http://10.0.0.5:8080', host: '10.0.0.5:8080', topic: 'nas' })
    expect(confirms({ method: 'PUT', origin: 'http://10.0.0.5:8080' }, ask)).toBe(true)
    for (const c of [undefined, { method: 'POST', origin: 'http://10.0.0.5:8080' }, { method: 'PUT', origin: 'http://10.0.0.5' }]) expect(confirms(c, ask)).toBe(false)
    const d = plan({ ...a, url: 'https://door.example/open' }, 'https:')
    if ('fail' in d) throw new Error(d.fail)
    expect(askOf(d, 'Open', 't')).toMatchObject({ method: 'POST', origin: 'https://door.example', host: 'door.example' })
  })

  it('keeps allowances per person, topic and address, the newest last, at most MAX_ALLOWANCES', () => {
    let list = withAllowance([], { user: 1, topic: 'nas', origin: 'http://10.0.0.5', at: 1 })
    list = withAllowance(list, { user: 1, topic: 'NAS', origin: 'http://10.0.0.5', at: 2 })
    expect(list).toEqual([{ user: 1, topic: 'NAS', origin: 'http://10.0.0.5', at: 2 }])
    expect(isAllowed(list, 1, 'nas', 'http://10.0.0.5')).toBe(true)
    expect(isAllowed(list, 2, 'nas', 'http://10.0.0.5')).toBe(false)
    expect(isAllowed(list, 1, 'nas', 'https://10.0.0.5')).toBe(false)
    for (let i = 0; i < MAX_ALLOWANCES + 5; i++) list = withAllowance(list, { user: 1, topic: `t${i}`, origin: 'http://10.0.0.5', at: 3 + i })
    expect(list).toHaveLength(MAX_ALLOWANCES)
    expect(list[0].topic).toBe('t5')
    expect(readAllowances({ v: 1, allowed: [...list.slice(0, 2), { user: 1.5, topic: 'x', origin: 'y', at: 1 }, 'x', null] })).toEqual(list.slice(0, 2))
    for (const doc of [null, 'x', 3, {}, { allowed: {} }]) expect(readAllowances(doc)).toEqual([])
  })

  it('reads a confirmation only when it is well-formed', () => {
    expect(confirmOf({ confirm: { method: 'POST', origin: 'http://x', remember: true } })).toEqual({ method: 'POST', origin: 'http://x', remember: true })
    expect(confirmOf({ confirm: { method: 'POST', origin: 'http://x', remember: 'yes' } })).toEqual({ method: 'POST', origin: 'http://x', remember: false })
    for (const d of [null, {}, { confirm: null }, { confirm: { method: 'POST' } }, { confirm: { method: 1, origin: 'x' } }]) expect(confirmOf(d)).toBeUndefined()
  })

  it('reads only well-formed run requests', () => {
    expect(isRunRequest({ type: 'skirl-run', message: 'm', action: 'a' })).toBe(true)
    for (const d of [null, 'x', { type: 'skirl-run', message: 'm' }, { type: 'other', message: 'm', action: 'a' }, { type: 'skirl-run', message: 1, action: 'a' }])
      expect(isRunRequest(d)).toBe(false)
  })
})
