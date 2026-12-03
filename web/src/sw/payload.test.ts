// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from 'vitest'
import { parseDeclared, parsePush, receiptOf } from './payload.ts'

const origin = 'https://notify.example.com'
const notification = (over: Record<string, unknown> = {}, skirl: Record<string, unknown> = {}) => ({
  title: 'Mail server down',
  body: 'SMTP',
  navigate: `${origin}/m/abcdefghijkl`,
  tag: 't3:abcdefghijkl',
  silent: false,
  mutable: true,
  data: { skirl: { v: 1, id: 'abcdefghijkl', topic: 'alerts', priority: 5, time: 1, receipt: 'AAAAAAAAAAAAAAAAAAAAAA', unread: 3, ...skirl } },
  ...over,
})
const push = (over: Record<string, unknown> = {}, skirl: Record<string, unknown> = {}) =>
  JSON.stringify({ web_push: 8030, mutable: true, notification: notification(over, skirl) })

const full = {
  title: 'Mail server down',
  body: 'SMTP',
  tag: 't3:abcdefghijkl',
  url: `${origin}/m/abcdefghijkl`,
  id: 'abcdefghijkl',
  receipt: 'AAAAAAAAAAAAAAAAAAAAAA',
  unread: 3,
  actions: [],
  image: '',
  time: 1,
  withdrawn: [],
  group: null,
}

describe('parsePush', () => {
  it("reads Skirl's payload from notification.data.skirl", () => {
    expect(parsePush(push(), origin)).toEqual(full)
  })

  // RC7: a message's repeats group, and only a well-formed one.
  it('reads the group of a repeat', () => {
    expect(parsePush(push({}, { group: { seq: 41, count: 12, update: true } }), origin)?.group).toEqual({ seq: 41, count: 12, update: true })
    expect(parsePush(push({}, { group: { seq: -1, count: 12 } }), origin)?.group).toBeNull()
  })

  // docs/specs/T4.md, item 2: what went lately, for the worker to close.
  it('reads the sequences deleted or cleared lately, and only well-formed ones', () => {
    const withdrawn = [
      { tag: 't3:backup', time: 1795600000, why: 'deleted' },
      { tag: 't12:Ab-_9', time: 1795600001, why: 'cleared' },
      { tag: 'backup', time: 1, why: 'deleted' }, // not a tag of this server's
      { tag: 't3:backup', time: '1', why: 'deleted' },
      { tag: 't3:backup', time: 1, why: 'gone' },
      { tag: 't3:has space', time: 1, why: 'deleted' },
      null,
    ]
    expect(parsePush(push({}, { withdrawn }), origin)?.withdrawn).toEqual(withdrawn.slice(0, 2))
    expect(parsePush(push({}, { withdrawn: 'x' }), origin)?.withdrawn).toEqual([])
  })

  // docs/specs/T3.md, D12: never half an emoji, and a cut says so.
  it('shortens text too long at a character, with …', () => {
    const v = parsePush(push({ title: `${'a'.repeat(1023)}🙂`, body: `${'b'.repeat(4094)}🙂🙂` }), origin)
    expect(v?.title).toBe(`${'a'.repeat(1023)}…`)
    expect(v?.body).toBe(`${'b'.repeat(4094)}…`)
    expect(parsePush(push({ body: 'b'.repeat(4096) }), origin)?.body).toBe('b'.repeat(4096))
  })

  it('is null for anything else', () => {
    const others = [
      null,
      '',
      'not json',
      '42',
      '[]',
      JSON.stringify({ title: 'x' }),
      JSON.stringify({ notification: { title: 'x' } }),
      JSON.stringify({ notification: { title: 'x', data: { skirl: { id: 'x' } } } }),
      // Skirl's part at the top level is not where this server puts it.
      JSON.stringify({ web_push: 8030, notification: { title: 'x' }, skirl: { v: 1, id: 'x' } }),
    ]
    for (const text of others) expect(parsePush(text, origin)).toBeNull()
  })

  it('keeps clicks on this server', () => {
    expect(parsePush(push({ navigate: 'https://evil.example/m/x' }), origin)?.url).toBe(`${origin}/m/abcdefghijkl`)
    expect(parsePush(push({ navigate: 'javascript:alert(1)' }), origin)?.url).toBe(`${origin}/m/abcdefghijkl`)
    expect(parsePush(push({ navigate: '/settings' }), origin)?.url).toBe(`${origin}/settings`)
    expect(parsePush(push({ navigate: undefined }, { id: '' }), origin)?.url).toBe(`${origin}/inbox`)
  })

  it('shows a picture only from this server\'s /file/', () => {
    expect(parsePush(push({ image: `${origin}/file/abc.png` }), origin)?.image).toBe(`${origin}/file/abc.png`)
    expect(parsePush(push({ image: '/file/abc.png' }), origin)?.image).toBe(`${origin}/file/abc.png`)
    for (const image of ['https://evil.example/file/x.png', `${origin}/api/v1/auth/me`, 'javascript:alert(1)', 42]) {
      expect(parsePush(push({ image }), origin)?.image).toBe('')
    }
  })

  it('takes up to two actions with an allowed URL', () => {
    const p = parsePush(
      push({}, {
        actions: [
          { label: 'Bad', url: 'javascript:alert(1)' },
          { label: 'Open monitor', url: 'https://status.example.com' },
          { label: '', url: 'https://x.example' },
          { label: 'Call', url: 'tel:+27215550100' },
          { label: 'Third', url: 'https://example.com/3' },
        ],
      }),
      origin,
    )
    expect(p?.actions).toEqual([
      { label: 'Open monitor', url: 'https://status.example.com/' },
      { label: 'Call', url: 'tel:+27215550100' },
    ])
  })

  it('takes an http action by its id only', () => {
    const p = parsePush(
      push({}, {
        actions: [
          { label: 'Odd id', run: '../x' },
          { label: 'Open door', run: 'aB3_x-9', url: 'https://ignored.example' },
          { label: 'Camera', url: 'https://cam.example' },
        ],
      }),
      origin,
    )
    expect(p?.actions).toEqual([
      { label: 'Open door', run: 'aB3_x-9' },
      { label: 'Camera', url: 'https://cam.example/' },
    ])
  })

  it('drops a malformed receipt or badge count, and falls back for the title', () => {
    const p = parsePush(push({ title: '' }, { receipt: '../../api/v1/users', unread: -1 }), origin)
    expect(p?.receipt).toBe('')
    expect(p?.unread).toBeNull()
    expect(p?.title).toBe('alerts')
    expect(parsePush(push({ title: 7 }, { topic: undefined }), origin)?.title).toBe('Skirl')
  })
})

// What a browser with Declarative Web Push hands the worker for a mutable
// push: no data, the Notification it made. A Notification's fields are
// getters on its prototype, so the stand-ins here are class instances too.
class FakeNotification {
  #f: Record<string, unknown>
  constructor(f: Record<string, unknown>) {
    this.#f = f
  }
  get title() {
    return this.#f.title
  }
  get body() {
    return this.#f.body
  }
  get tag() {
    return this.#f.tag
  }
  get navigate() {
    return this.#f.navigate
  }
  get data() {
    return this.#f.data
  }
}

describe('parseDeclared', () => {
  it("reads Skirl's part from the notification's data", () => {
    expect(parseDeclared(new FakeNotification(notification()), origin)).toEqual(full)
  })

  it("without Skirl's part, shows the notification's own title, body and link", () => {
    expect(parseDeclared(new FakeNotification(notification({ data: null })), origin)).toEqual({
      title: 'Mail server down',
      body: 'SMTP',
      tag: 't3:abcdefghijkl',
      url: `${origin}/m/abcdefghijkl`,
      id: '',
      receipt: '',
      unread: null,
      actions: [],
      image: '',
      time: 0,
      withdrawn: [],
      group: null,
    })
    // No link, or one to another site: the inbox.
    expect(parseDeclared(new FakeNotification(notification({ data: {}, navigate: undefined })), origin)?.url).toBe(`${origin}/inbox`)
    expect(parseDeclared(new FakeNotification(notification({ data: {}, navigate: 'https://evil.example/' })), origin)?.url).toBe(`${origin}/inbox`)
  })

  it('is null without a notification that has a title', () => {
    for (const n of [null, undefined, 'x', 42, [], new FakeNotification({ body: 'no title', data: {} })]) {
      expect(parseDeclared(n, origin)).toBeNull()
    }
  })
})

// docs/specs/T5.md, section 1: the token is read first, on its own.
describe('receiptOf', () => {
  it('reads the token from the payload, or from the notification the browser made', () => {
    expect(receiptOf(push(), null)).toBe('AAAAAAAAAAAAAAAAAAAAAA')
    expect(receiptOf(null, new FakeNotification(notification()))).toBe('AAAAAAAAAAAAAAAAAAAAAA')
    expect(receiptOf('not json', new FakeNotification(notification()))).toBe('AAAAAAAAAAAAAAAAAAAAAA')
  })

  it('is "" for a malformed token, a push that is not Skirl\'s, or a notification whose data cannot be read', () => {
    const unreadable = {
      get data(): unknown {
        throw new TypeError('no')
      },
    }
    for (const [text, n] of [
      [push({}, { receipt: '../../api/v1/users' }), null],
      [JSON.stringify({ notification: { data: { skirl: { receipt: 'AAAAAAAAAAAAAAAAAAAAAA' } } } }), null],
      ['not json', null],
      [null, unreadable],
      [null, null],
    ] as const) {
      expect(receiptOf(text, n)).toBe('')
    }
  })
})
