// SPDX-License-Identifier: AGPL-3.0-only

// Repeats in the worker (sw/group.ts, docs/specs/RC7.md): an update
// replaces the group's notification in place, quietly; a closed one is
// reported; what an update does when its notification is gone, per
// engine; every optional global missing.

import { describe, expect, it } from 'vitest'
import { onClick } from './click.ts'
import type { Env } from './env.ts'
import { classicPush, declaredPush, fake, note, TOKEN } from './fakes.ts'
import { groupToken, onClose, planUpdate, readGroup, updatePlan } from './group.ts'
import { onPush } from './handle.ts'

const ALERT_TAG = 't3:first0000001'
const update = { group: { seq: 41, count: 12, update: true } }
const updatePush = () => classicPush({ title: '×12 Mail server down', tag: ALERT_TAG, silent: true }, update)
const closedPosts = (f: ReturnType<typeof fake>) => f.posted.filter((p) => p.url === `/api/v1/receipts/${TOKEN}/closed`)

const UA = {
  chromium: 'Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36',
  firefox: 'Mozilla/5.0 (X11; Linux x86_64; rv:145.0) Gecko/20100101 Firefox/145.0',
  firefoxAndroid: 'Mozilla/5.0 (Android 15; Mobile; rv:145.0) Gecko/145.0 Firefox/145.0',
  safari: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.0 Safari/605.1.15',
}

describe('readGroup', () => {
  it('reads a well-formed group, and nothing else', () => {
    expect(readGroup({ seq: 41, count: 12, update: true })).toEqual({ seq: 41, count: 12, update: true })
    expect(readGroup({ seq: 41, count: 1 })).toEqual({ seq: 41, count: 1, update: false })
    for (const bad of [null, 'x', [], { seq: 0, count: 1 }, { seq: 1.5, count: 1 }, { seq: 1, count: 0 }, { seq: '1', count: 1 }, { seq: 1 }]) {
      expect(readGroup(bad), JSON.stringify(bad)).toBeNull()
    }
  })
})

describe('an update (classic push, data.skirl.group.update)', () => {
  it('replaces the notification with its tag in place: no banner, no sound, the newest text', async () => {
    const closed: string[] = []
    const f = fake([note(ALERT_TAG, { receipt: TOKEN, group: { seq: 41, count: 1, update: false } }, closed)])
    await onPush(updatePush(), f.env)
    expect(f.receipts().length).toBe(1)
    expect(f.shown).toHaveLength(1)
    const { title, options } = f.shown[0]!
    expect(title).toBe('×12 Mail server down')
    expect(options).toMatchObject({ tag: ALERT_TAG, silent: true, renotify: false, body: 'SMTP port 25 not responding' })
    expect((options?.data as { group?: unknown } | undefined)?.group).toEqual(update.group)
    expect(closed).toEqual([])
    expect(closedPosts(f)).toEqual([])
  })

  it('an alert of a group is shown as any push, and carries its group for the close report', async () => {
    const f = fake()
    await onPush(classicPush({}, { group: { seq: 41, count: 1, update: false } }), f.env)
    const options = f.shown[0]!.options as Record<string, unknown>
    expect(options.silent).toBeUndefined()
    expect(options.renotify).toBeUndefined()
    expect((options.data as { group?: unknown }).group).toEqual({ seq: 41, count: 1, update: false })
  })

  it('whose notification the person closed: tells the server, and per engine shows nothing or shows it again quietly', async () => {
    const cases: [string, string, boolean, boolean, 'none' | 'quiet'][] = [
      // engine, user agent, another Skirl notification showing, a window in view, what it does
      ['Chromium alone', UA.chromium, false, false, 'none'],
      ['Chromium beside another', UA.chromium, true, false, 'none'],
      ['Firefox on a computer, alone', UA.firefox, false, false, 'quiet'],
      ['Firefox on a computer, beside another', UA.firefox, true, false, 'none'],
      ['Firefox on a computer, in view', UA.firefox, false, true, 'none'],
      ['Firefox on Android', UA.firefoxAndroid, false, false, 'none'],
      ['Safari (classic)', UA.safari, true, true, 'quiet'],
      ['unknown', 'Something/1.0', false, false, 'quiet'],
    ]
    for (const [name, ua, others, visible, want] of cases) {
      const f = fake(others ? [note('t3:other', {}, [])] : [])
      f.env.navigator = { ...f.env.navigator, userAgent: ua }
      if (visible) f.env.clients!.matchAll = async () => [{ url: 'https://notify.example.com/inbox', visibilityState: 'visible', postMessage: () => undefined }]
      await onPush(updatePush(), f.env)
      expect(f.receipts().length, name).toBe(1)
      expect(closedPosts(f).length, name).toBe(1)
      expect(f.shown.length, name).toBe(want === 'none' ? 0 : 1)
      if (want === 'quiet') expect(f.shown[0]!.options, name).toMatchObject({ tag: ALERT_TAG, silent: true })
    }
  })

  it('with each optional global missing, in turn and at once: the receipt goes and it is shown quietly with its tag', async () => {
    const without: Record<string, (e: Env) => void> = {
      getNotifications: (e) => (e.registration = { showNotification: e.registration!.showNotification }),
      navigator: (e) => (e.navigator = undefined),
      clients: (e) => (e.clients = undefined),
      Notification: (e) => (e.Notification = undefined),
      keepalive: (e) => (e.keepalive = false),
    }
    for (const [name, remove] of [...Object.entries(without).map(([k, v]) => [k, [v]] as const), ['all at once', Object.values(without)] as const]) {
      // A notification showing with the tag, where it can be listed.
      const f = fake([note(ALERT_TAG, {}, [])])
      for (const r of remove) r(f.env)
      await onPush(updatePush(), f.env)
      expect(f.receipts().length, name).toBe(1)
      expect(f.shown.map((s) => s.options), name).toMatchObject([{ tag: ALERT_TAG, silent: true }])
      expect(f.beacons(), name).toEqual([])
    }
    // getNotifications that throws: replaced, as when it cannot be listed.
    const f = fake()
    f.env.registration!.getNotifications = async () => {
      throw new Error('no')
    }
    await onPush(updatePush(), f.env)
    expect(f.shown).toHaveLength(1)
    expect(closedPosts(f)).toEqual([])
    // Without fetch: nothing posted, still shown or not as planned.
    const g = fake([note(ALERT_TAG, {}, [])])
    g.env.fetch = undefined
    await onPush(updatePush(), g.env)
    expect(g.shown).toHaveLength(1)
  })

  it('a declarative push (WebKit) is left to the browser, update or not', async () => {
    const f = fake()
    await onPush(declaredPush({ tag: ALERT_TAG, silent: true }, update), f.env)
    expect(f.shown).toEqual([])
    expect(f.receipts().length).toBe(1)
  })
})

describe('planUpdate', () => {
  it('replaces whatever the engine when the notification is showing', () => {
    for (const e of ['chromium', 'firefox', 'firefox-android', 'other'] as const) expect(planUpdate(true, e, false, false)).toBe('replace')
  })
})

describe('updatePlan', () => {
  it('finds the notification by its tag', async () => {
    const f = fake([note('t3:other', {}, []), note(ALERT_TAG, {}, [])])
    expect(await updatePlan(ALERT_TAG, f.env)).toBe('replace')
    expect(await updatePlan('t3:gone', f.env)).toBe('none')
  })
})

describe('the close report', () => {
  const group = { seq: 41, count: 3, update: true }
  it("names the token of a group's notification, as shown or as a declarative push made it; nothing for any other", () => {
    expect(groupToken({ receipt: TOKEN, group })).toBe(TOKEN)
    expect(groupToken({ skirl: { v: 1, receipt: TOKEN, group } })).toBe(TOKEN)
    for (const d of [null, {}, { receipt: TOKEN }, { receipt: 'short', group }, { receipt: TOKEN, group: { seq: 0, count: 1 } }, { skirl: { receipt: TOKEN } }]) {
      expect(groupToken(d), JSON.stringify(d)).toBe('')
    }
  })

  it('notificationclose: posts closed for a group, nothing for any other, and never rejects', async () => {
    const f = fake()
    await onClose({ data: { receipt: TOKEN, group } }, f.env)
    expect(closedPosts(f)).toEqual([{ url: `/api/v1/receipts/${TOKEN}/closed`, init: expect.objectContaining({ method: 'POST', credentials: 'omit' }), body: { build: f.env.build } }])
    await onClose({ data: { receipt: TOKEN } }, f.env)
    expect(closedPosts(f)).toHaveLength(1)
    // Without fetch, with a fetch that fails, with data that throws.
    const g = fake()
    g.env.fetch = undefined
    await onClose({ data: { receipt: TOKEN, group } }, g.env)
    g.env.fetch = async () => {
      throw new TypeError('offline')
    }
    await onClose({ data: { receipt: TOKEN, group } }, g.env)
    const throwing = {
      get data(): unknown {
        throw new Error('gone')
      },
    }
    await onClose(throwing, g.env)
  })

  it("a tap closes a group's notification for good: the server hears, and the message opens", async () => {
    const f = fake()
    await onClick({ tag: ALERT_TAG, data: { id: 'abcdefghijkl', url: '/m/abcdefghijkl', receipt: TOKEN, group }, close: () => undefined }, '', f.env)
    expect(closedPosts(f)).toHaveLength(1)
    expect(f.opened).toEqual(['https://notify.example.com/m/abcdefghijkl'])
    const g = fake()
    await onClick({ tag: 't3:x', data: { id: 'abcdefghijkl', receipt: TOKEN }, close: () => undefined }, '', g.env)
    expect(closedPosts(g)).toEqual([])
  })
})
