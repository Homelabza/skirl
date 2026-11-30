// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from 'vitest'
import { move, moveOf, type MoveEnv, type PushSub } from './move.ts'

const KEY = 'B' + 'A'.repeat(86)
const TOKEN = 'AAAAAAAAAAAAAAAAAAAAAQ'

function sub(endpoint: string, gone: string[]): PushSub {
  return {
    endpoint,
    toJSON: () => ({ endpoint, keys: { p256dh: 'p-' + endpoint, auth: 'a-' + endpoint } }),
    unsubscribe: async () => {
      gone.push(endpoint)
      return true
    },
  }
}

function setup(answers: Record<string, Response>) {
  const calls: { url: string; init: RequestInit }[] = []
  const gone: string[] = []
  const kept: [string, string][] = []
  const subscribed: Uint8Array[] = []
  const env: MoveEnv = {
    origin: 'https://notify.example.com',
    fetch: async (url, init) => {
      calls.push({ url, init })
      return answers[url.replace('https://notify.example.com', '')]?.clone() ?? new Response(null, { status: 404 })
    },
    pushManager: {
      getSubscription: async () => sub('https://fcm.googleapis.com/fcm/send/old', gone),
      subscribe: async (o) => {
        subscribed.push(o.applicationServerKey)
        return sub('https://fcm.googleapis.com/fcm/send/new', gone)
      },
    },
    remember: async (key, endpoint) => void kept.push([key, endpoint]),
  }
  return { env, calls, gone, kept, subscribed }
}

describe('SEC1 DEV3: moving to a new push key', () => {
  it('reads the flag from the push, and nothing else', () => {
    expect(moveOf(JSON.stringify({ notification: { data: { skirl: { move: true } } } }))).toBe(true)
    expect(moveOf(JSON.stringify({ notification: { data: { skirl: { move: 'yes', key: KEY } } } }))).toBe(false)
    expect(moveOf('not json')).toBe(false)
  })

  it('takes the key from the server, never from the push, then moves with the same token', async () => {
    const s = setup({
      [`/api/v1/receipts/${TOKEN}/key`]: Response.json({ public_key: KEY }),
      [`/api/v1/receipts/${TOKEN}/move`]: new Response(null, { status: 204 }),
    })
    expect(await move(TOKEN, s.env)).toBe('moved')
    expect(s.calls.map((c) => c.url.split('/').slice(-1)[0])).toEqual(['key', 'move'])
    expect(s.calls.every((c) => c.init.credentials === 'omit')).toBe(true)
    expect(s.gone).toEqual(['https://fcm.googleapis.com/fcm/send/old'])
    expect(s.subscribed[0]?.length).toBe(65)
    expect(JSON.parse(String(s.calls[1]?.init.body))).toEqual({
      endpoint: 'https://fcm.googleapis.com/fcm/send/new',
      keys: { p256dh: 'p-https://fcm.googleapis.com/fcm/send/new', auth: 'a-https://fcm.googleapis.com/fcm/send/new' },
    })
    expect(s.kept).toEqual([[KEY, 'https://fcm.googleapis.com/fcm/send/new']])
  })

  it('does nothing for a token the server does not know (a forged push)', async () => {
    const s = setup({})
    expect(await move(TOKEN, s.env)).toBe('nothing')
    expect(s.gone).toEqual([])
    expect(s.subscribed).toEqual([])
  })

  it('remembers the old endpoint when the server did not take the new one, for the page to name', async () => {
    const s = setup({ [`/api/v1/receipts/${TOKEN}/key`]: Response.json({ public_key: KEY }) })
    expect(await move(TOKEN, s.env)).toBe('failed')
    expect(s.kept).toEqual([[KEY, 'https://fcm.googleapis.com/fcm/send/old']])
  })
})
