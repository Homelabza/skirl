// SPDX-License-Identifier: AGPL-3.0-only

// The push handler with every optional global missing, each step failing in
// turn, and the shape WebKit hands a mutable declarative push
// (docs/specs/T5.md, sections 1 and 4).

import { describe, expect, it } from 'vitest'
import type { Env } from './env.ts'
import { classicPush, DeclaredNotification, declaredPush, fake, never, note, notification, TOKEN, BUILD, WEBKIT_REFUSAL, webkitShow } from './fakes.ts'
import { BADGE, ICON, onPush } from './handle.ts'

/** Resolves with onPush's promise, or fails the test if it is still pending after ms. */
async function settles(p: Promise<void>, ms = 500): Promise<void> {
  let timer: ReturnType<typeof setTimeout> | undefined
  const late = new Promise<never>((_, reject) => {
    timer = setTimeout(() => reject(new Error(`the push event was still held after ${ms} ms`)), ms)
  })
  try {
    await Promise.race([p, late])
  } finally {
    clearTimeout(timer)
  }
}

const withdrawn = [{ tag: 't3:backup', time: 1795600000, why: 'deleted' }]

describe('a classic push (event.data)', () => {
  it('posts the receipt first, with the build, then shows everything', async () => {
    const f = fake()
    await settles(onPush(classicPush({ image: '/file/cam.jpg' }, { actions: [{ label: 'Open monitor', url: 'https://status.example.com' }] }), f.env))
    expect(f.log[0]).toBe(`fetch /api/v1/receipts/${TOKEN}`)
    expect(f.receipts()).toEqual([
      {
        url: `/api/v1/receipts/${TOKEN}`,
        init: { method: 'POST', credentials: 'omit', keepalive: true, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ build: BUILD }) },
        body: { build: BUILD },
      },
    ])
    expect(f.shown).toEqual([
      {
        title: 'Mail server down',
        options: {
          body: 'SMTP port 25 not responding',
          tag: 't3:abcdefghijkl',
          icon: ICON,
          badge: BADGE,
          image: 'https://notify.example.com/file/cam.jpg',
          data: {
            id: 'abcdefghijkl',
            url: 'https://notify.example.com/m/abcdefghijkl',
            time: 1795600000,
            receipt: TOKEN,
            actions: [{ action: 'a0', label: 'Open monitor', url: 'https://status.example.com/', run: undefined }],
          },
          actions: [{ action: 'a0', title: 'Open monitor' }],
        },
      },
    ])
    expect(f.badges).toEqual([3])
    expect(f.beacons()).toEqual([])
  })

  it('with each optional global missing in turn, and all at once: the receipt goes and a notification shows', async () => {
    const without: Record<string, (e: Env) => void> = {
      Notification: (e) => (e.Notification = undefined),
      setAppBadge: (e) => (e.navigator = { userAgent: 'x' }),
      navigator: (e) => (e.navigator = undefined),
      getNotifications: (e) => (e.registration = { showNotification: e.registration!.showNotification }),
      clients: (e) => (e.clients = undefined),
      'AbortSignal.timeout': (e) => (e.timeout = undefined),
      'keepalive': (e) => (e.keepalive = false),
    }
    const cases: [string, ((e: Env) => void)[]][] = [...Object.entries(without).map(([k, v]) => [k, [v]] as [string, ((e: Env) => void)[]]), ['all at once', Object.values(without)]]
    for (const [name, remove] of cases) {
      const f = fake()
      for (const r of remove) r(f.env)
      await settles(onPush(classicPush({}, { withdrawn, actions: [{ label: 'Open monitor', url: 'https://status.example.com' }] }), f.env))
      expect(f.receipts().map((r) => r.body), name).toEqual([{ build: BUILD }])
      expect(f.shown.map((s) => s.title), name).toEqual(['Mail server down'])
      // Missing is not failing: nothing to report.
      expect(f.beacons(), name).toEqual([])
    }
  })

  it('without Notification.maxActions (Safari), shows no buttons', async () => {
    const f = fake()
    f.env.Notification = function Notification() {}
    await settles(onPush(classicPush({}, { actions: [{ label: 'Open monitor', url: 'https://status.example.com' }] }), f.env))
    expect(f.shown[0].options).not.toHaveProperty('actions')
    expect(f.shown[0].options?.data).toMatchObject({ actions: [] })
  })

  it("refused as WebKit refuses a declarative push's notification without navigate: the receipt still goes, the beacon says show and TypeError", async () => {
    const f = fake()
    f.env.registration!.showNotification = webkitShow(f.log)
    await settles(onPush(classicPush(), f.env))
    expect(f.receipts().map((r) => r.body)).toEqual([{ build: BUILD }])
    expect(f.beacons()).toEqual([{ build: BUILD, step: 'show', error: 'TypeError', message: WEBKIT_REFUSAL }])
    // Everything, then plainly, then the title alone.
    expect(f.log.filter((l) => l.startsWith('show'))).toHaveLength(3)
    expect(f.badges).toEqual([3])
  })

  it('refused with everything: shown plainly, and the beacon names what was left out', async () => {
    for (const [what, over, skirl, step] of [
      ['buttons', {}, { actions: [{ label: 'Open monitor', url: 'https://status.example.com' }] }, 'actions'],
      ['a picture', { image: '/file/cam.jpg' }, {}, 'image'],
    ] as const) {
      const f = fake()
      const show = f.env.registration!.showNotification
      f.env.registration!.showNotification = async (title, options) => {
        if (options && 'icon' in options) throw new TypeError('Failed to execute showNotification: the extras are not supported')
        return show(title, options)
      }
      await settles(onPush(classicPush(over, skirl), f.env))
      expect(f.shown, what).toEqual([{ title: 'Mail server down', options: { body: 'SMTP port 25 not responding', tag: 't3:abcdefghijkl', data: expect.objectContaining({ receipt: TOKEN }) } }])
      expect(f.beacons(), what).toEqual([{ build: BUILD, step, error: 'TypeError', message: 'Failed to execute showNotification: the extras are not supported' }])
      expect(f.receipts(), what).toHaveLength(1)
    }
  })

  it('each step throwing in turn: the receipt goes, the beacon names the step, the others still run', async () => {
    const steps: [string, (f: ReturnType<typeof fake>, closed: string[]) => void, { shown: number; badge: boolean; closed: boolean }][] = [
      [
        'receipt',
        (f) => {
          const ok = f.env.fetch!
          f.env.fetch = (url, init) => (url.endsWith('/failure') ? ok(url, init) : (f.log.push(`fetch ${url}`), Promise.reject(new TypeError('Load failed'))))
        },
        { shown: 1, badge: true, closed: true },
      ],
      [
        'actions',
        (f) => {
          f.env.Notification = {
            get maxActions(): number {
              throw new ReferenceError('maxActions is not defined')
            },
          }
        },
        { shown: 1, badge: true, closed: true },
      ],
      ['show', (f) => (f.env.registration!.showNotification = () => Promise.reject(new TypeError('No notification permission'))), { shown: 0, badge: true, closed: true }],
      [
        'badge',
        (f) => {
          f.env.navigator!.setAppBadge = () => {
            throw new DOMException('Not allowed', 'NotAllowedError')
          }
        },
        { shown: 1, badge: false, closed: true },
      ],
      ['withdrawn', (f) => (f.env.registration!.getNotifications = () => Promise.reject(new TypeError('getNotifications failed'))), { shown: 1, badge: true, closed: false }],
    ]
    for (const [step, breakIt, still] of steps) {
      const closed: string[] = []
      const f = fake([note('t3:backup', { id: 'backup', time: 1 }, closed)])
      breakIt(f, closed)
      await settles(onPush(classicPush({}, { withdrawn }), f.env))
      expect(f.log, step).toContain(`fetch /api/v1/receipts/${TOKEN}`)
      expect(f.beacons().map((b) => b?.step), step).toEqual([step])
      expect(f.shown.length, step).toBe(still.shown)
      expect(f.badges.length > 0, step).toBe(still.badge)
      expect(closed.length > 0, step).toBe(still.closed)
    }
  })

  it('a receipt that cannot be sent is tried once more without keepalive, and nothing waits on it', async () => {
    const f = fake()
    const tries: (boolean | undefined)[] = []
    f.env.fetch = async (_, init) => {
      tries.push(init.keepalive)
      throw new TypeError('Failed to fetch')
    }
    await settles(onPush(classicPush(), f.env))
    // The receipt twice, then its beacon twice: all failing, dropped.
    expect(tries).toEqual([true, undefined, true, undefined])
    expect(f.shown).toHaveLength(1)
  })

  it('a badge that never settles holds the push for at most a second', async () => {
    const f = fake()
    f.env.navigator!.setAppBadge = never
    await settles(onPush(classicPush(), f.env))
    expect(f.shown).toHaveLength(1)
  })

  it('without a receipt token: shown, and nothing is posted', async () => {
    const f = fake()
    await settles(onPush(classicPush({}, { receipt: '' }), f.env))
    expect(f.shown.map((s) => s.title)).toEqual(['Mail server down'])
    expect(f.posted).toEqual([])
  })

  it('a payload that is not Skirl\'s, or not JSON: a generic notification, and nothing is posted', async () => {
    for (const text of ['not json', '{"title":"x"}', JSON.stringify({ notification: { title: 'x', data: { skirl: { receipt: TOKEN } } } })]) {
      const f = fake()
      await settles(onPush({ data: { text: () => text } }, f.env))
      expect(f.shown.map((s) => s.title), text).toEqual(['New notification'])
      expect(f.posted, text).toEqual([])
    }
    // Data that cannot even be read.
    const f = fake()
    const unreadable = {
      text: (): string => {
        throw new TypeError('not text')
      },
    }
    await settles(onPush({ data: unreadable }, f.env))
    expect(f.shown.map((s) => s.title)).toEqual(['New notification'])
    expect(f.posted).toEqual([])
  })

  it("a beacon never carries the message's title or body, or the token", async () => {
    const f = fake()
    f.env.registration!.showNotification = (title, options) =>
      Promise.reject(new TypeError(`Could not show "${title}": ${options?.body ?? ''}\n at /api/v1/receipts/${TOKEN}`))
    await settles(onPush(classicPush(), f.env))
    const [b] = f.beacons()
    expect(b?.message).toBe('Could not show "…": … at /api/v1/receipts/…')
    expect(JSON.stringify(f.posted.map((p) => p.body))).not.toMatch(/Mail server down|SMTP port|alerts|AAAAAAAAAAAAAAAAAAAAAA/)
  })
})

describe('a declarative push (event.notification set, event.data null: WebKit)', () => {
  it('posts the receipt with the build, leaves showing it to the browser, and is not held by a badge that never settles', async () => {
    const f = fake()
    f.env.registration!.showNotification = webkitShow(f.log)
    let badged: number | undefined
    f.env.navigator!.setAppBadge = (n) => {
      badged = n
      return never()
    }
    // A wait that never ends: only not waiting on the badge lets this settle.
    f.env.wait = never
    await settles(onPush(declaredPush(), f.env))
    expect(f.receipts().map((r) => r.body)).toEqual([{ build: BUILD }])
    expect(f.log.filter((l) => l.startsWith('show'))).toEqual([])
    expect(badged).toBe(3)
    expect(f.beacons()).toEqual([])
  })

  it('a receipt request that never answers holds the declared notification back for a few seconds at most', async () => {
    const f = fake()
    let asked = 0
    f.env.fetch = () => {
      asked++
      return never()
    }
    await settles(onPush(declaredPush(), f.env))
    expect(asked).toBe(1)
  })

  it('with every optional global missing, in turn and at once: the receipt still goes and nothing is shown', async () => {
    const without: ((e: Env) => void)[] = [
      (e) => (e.Notification = undefined),
      (e) => (e.navigator = undefined),
      (e) => (e.registration = undefined),
      (e) => (e.clients = undefined),
    ]
    for (const remove of [...without.map((w) => [w]), without]) {
      const f = fake()
      for (const r of remove) r(f.env)
      await settles(onPush(declaredPush({}, { withdrawn }), f.env))
      expect(f.receipts().map((r) => r.body)).toEqual([{ build: BUILD }])
      expect(f.shown).toEqual([])
      expect(f.beacons()).toEqual([])
    }
  })

  it('closes the withdrawn ones, but not its own', async () => {
    const closed: string[] = []
    const f = fake([note('t3:backup', { skirl: { time: 1 } }, closed), note('t3:abcdefghijkl', {}, closed)])
    await settles(onPush(declaredPush({}, { withdrawn: [...withdrawn, { tag: 't3:abcdefghijkl', time: 1795600000, why: 'deleted' }] }), f.env))
    expect(closed).toEqual(['t3:backup'])
  })

  it('each step throwing in turn: the receipt goes, the beacon names the step, the event settles', async () => {
    const cases: [string, (f: ReturnType<typeof fake>) => void, Record<string, unknown>][] = [
      [
        'receipt',
        (f) => {
          const ok = f.env.fetch!
          f.env.fetch = (url, init) => (url.endsWith('/failure') ? ok(url, init) : (f.log.push(`fetch ${url}`), Promise.reject(new TypeError('Load failed'))))
        },
        {},
      ],
      ['parse', () => undefined, { bodyThrows: true }],
      ['badge', (f) => (f.env.navigator!.setAppBadge = () => Promise.reject(new TypeError('badge refused'))), {}],
      ['withdrawn', (f) => (f.env.registration!.getNotifications = () => Promise.reject(new TypeError('getNotifications failed'))), {}],
    ]
    for (const [step, breakIt, over] of cases) {
      const f = fake([note('t3:backup', { skirl: { time: 1 } }, [])])
      breakIt(f)
      await settles(onPush({ data: null, notification: new DeclaredNotification({ ...notification({}, { withdrawn }), ...over }) }, f.env))
      // The badge is not waited on: its beacon follows on its own.
      await new Promise((r) => setTimeout(r, 5))
      expect(f.log, step).toContain(`fetch /api/v1/receipts/${TOKEN}`)
      expect(f.beacons().map((b) => b?.step), step).toEqual([step])
      expect(f.shown, step).toEqual([])
    }
  })

  it('a declared notification that is not Skirl\'s: nothing shown, nothing posted', async () => {
    const f = fake()
    await settles(onPush({ data: null, notification: new DeclaredNotification({ title: 'Hello', data: null }) }, f.env))
    expect(f.shown).toEqual([])
    expect(f.posted).toEqual([])
  })
})

describe('a withdrawal', () => {
  const push = { data: { text: () => JSON.stringify({ skirl: { v: 1, withdraw: withdrawn }, }) } }

  it('closes the withdrawn one while another of the site still shows', async () => {
    const closed: string[] = []
    const f = fake([note('t3:backup', { time: 1 }, closed), note('t3:other', { time: 1 }, closed)])
    await settles(onPush(push, f.env))
    expect(closed).toEqual(['t3:backup'])
    expect(f.posted).toEqual([])
  })

  it('without clients (no telling whether a window is in view): the only one is replaced, never left showing nothing', async () => {
    const closed: string[] = []
    const f = fake([note('t3:backup', { id: 'backup', time: 1 }, closed)])
    f.env.clients = undefined
    await settles(onPush(push, f.env))
    expect(f.shown.map((s) => s.title)).toEqual(['This message was deleted.'])
  })

  it('without getNotifications or a navigator: does nothing, and settles', async () => {
    const f = fake()
    f.env.registration = { showNotification: f.env.registration!.showNotification }
    f.env.navigator = undefined
    await settles(onPush(push, f.env))
    expect(f.shown).toEqual([])
  })
})
