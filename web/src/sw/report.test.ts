// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from 'vitest'
import { BUILD, fake, TOKEN } from './fakes.ts'
import { describeError, reporter } from './report.ts'

describe('describeError', () => {
  it("gives the error's name and its message on one line, at most 200 characters", () => {
    expect(describeError(new TypeError('a\n  b'))).toEqual({ error: 'TypeError', message: 'a b' })
    expect(describeError(new DOMException('Not allowed', 'NotAllowedError'))).toEqual({ error: 'NotAllowedError', message: 'Not allowed' })
    expect(describeError(new Error('x'.repeat(300))).message).toHaveLength(200)
    // Never half an emoji.
    expect(describeError(new Error(`${'x'.repeat(199)}🙂`)).message).toBe('x'.repeat(199))
  })

  it('is Error with no message for anything else, or an odd name', () => {
    expect(describeError('the title of a message')).toEqual({ error: 'Error', message: '' })
    expect(describeError(null)).toEqual({ error: 'Error', message: '' })
    expect(describeError({ name: 'Not a name!', message: 'm' })).toEqual({ error: 'Error', message: 'm' })
    const bad = {
      get name(): string {
        throw new Error('no')
      },
    }
    expect(describeError(bad)).toEqual({ error: 'Error', message: '' })
  })

  it('takes out what it must not carry', () => {
    expect(describeError(new Error(`Mail server down at ${TOKEN}`), [TOKEN, 'Mail server down', 'ok'])).toEqual({ error: 'Error', message: '… at …' })
  })
})

describe('reporter', () => {
  it('sends one beacon per step, to this server, and none without a token', async () => {
    const f = fake()
    const r = reporter(f.env, TOKEN)
    r.fail('badge', new TypeError('one'))
    r.fail('badge', new TypeError('two'))
    r.fail('show', new TypeError('three'))
    await r.settled()
    expect(f.posted.map((p) => [p.url, p.init.credentials, p.body])).toEqual([
      [`/api/v1/receipts/${TOKEN}/failure`, 'omit', { build: BUILD, step: 'badge', error: 'TypeError', message: 'one' }],
      [`/api/v1/receipts/${TOKEN}/failure`, 'omit', { build: BUILD, step: 'show', error: 'TypeError', message: 'three' }],
    ])
    const none = fake()
    const n = reporter(none.env, '')
    n.fail('show', new TypeError('x'))
    await n.settled()
    expect(none.posted).toEqual([])
  })

  it('drops a beacon that fails, and one with no fetch to send it', async () => {
    const f = fake()
    f.env.fetch = () => Promise.reject(new TypeError('offline'))
    const r = reporter(f.env, TOKEN)
    r.fail('show', new TypeError('x'))
    await expect(r.settled()).resolves.toBeUndefined()
    f.env.fetch = undefined
    const s = reporter(f.env, TOKEN)
    s.fail('show', new TypeError('x'))
    await expect(s.settled()).resolves.toBeUndefined()
  })
})
