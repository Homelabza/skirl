// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from 'vitest'
import { onClick } from './click.ts'
import { BUILD, fake, origin, TOKEN } from './fakes.ts'

const clicked = (data: unknown, closes: () => void = () => undefined) => ({ tag: 't3:abcdefghijkl', data, close: closes })
const classic = { id: 'abcdefghijkl', url: `${origin}/m/abcdefghijkl`, time: 1, receipt: TOKEN, actions: [{ action: 'a0', label: 'Camera', url: 'https://cam.example/' }] }

describe('onClick', () => {
  it('tells an open app window where to go, or opens one', async () => {
    const f = fake()
    const sent: unknown[] = []
    f.env.clients!.matchAll = async () => [
      { url: `${origin}/manifest.webmanifest`, postMessage: () => sent.push('manifest') },
      { url: `${origin}/inbox`, postMessage: (m) => sent.push(m), focus: async () => undefined },
    ]
    await onClick(clicked(classic), '', f.env)
    expect(sent).toEqual([{ type: 'skirl-navigate', path: '/m/abcdefghijkl' }])
    f.env.clients!.matchAll = async () => []
    await onClick(clicked(classic), '', f.env)
    expect(f.opened).toEqual([`${origin}/m/abcdefghijkl`])
    await onClick(clicked(classic), 'a0', f.env)
    expect(f.opened).toEqual([`${origin}/m/abcdefghijkl`, 'https://cam.example/'])
    expect(f.posted).toEqual([])
  })

  // docs/specs/T5.md: what the browser showed by itself for a declarative push.
  it("opens the message of a notification the browser made from a declarative push", async () => {
    const f = fake()
    await onClick(clicked({ skirl: { v: 1, id: 'abcdefghijkl', receipt: TOKEN } }), '', f.env)
    expect(f.opened).toEqual([`${origin}/m/abcdefghijkl`])
  })

  it('never opens another site', async () => {
    const f = fake()
    await onClick(clicked({ url: 'https://evil.example/' }), '', f.env)
    expect(f.opened).toEqual([])
  })

  it('without clients, or with nothing usable in data: does nothing, and settles', async () => {
    const f = fake()
    f.env.clients = undefined
    for (const data of [classic, null, 'x', { actions: 'x' }]) {
      await onClick(clicked(data), '', f.env)
      await onClick(clicked(data), 'a0', f.env)
    }
    expect(f.posted).toEqual([])
  })

  it('a click that fails is reported with the receipt token the notification carries', async () => {
    for (const data of [classic, { skirl: { v: 1, id: 'abcdefghijkl', receipt: TOKEN } }]) {
      const f = fake()
      f.env.clients!.openWindow = () => Promise.reject(new TypeError('Not allowed to open a window.'))
      await onClick(
        clicked(data, () => {
          throw new Error('already closed')
        }),
        '',
        f.env,
      )
      expect(f.beacons()).toEqual([{ build: BUILD, step: 'click', error: 'Error', message: 'already closed' }])
    }
    // No token: nothing goes.
    const f = fake()
    f.env.clients!.openWindow = () => Promise.reject(new TypeError('Not allowed to open a window.'))
    await onClick(clicked({ ...classic, receipt: '' }), '', f.env)
    expect(f.posted).toEqual([])
  })
})
