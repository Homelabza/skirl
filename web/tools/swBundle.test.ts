// SPDX-License-Identifier: AGPL-3.0-only

// The built service worker (src/sw.ts, bundled as the build bundles it),
// run in a stand-in for a worker's global scope with the globals an engine
// may lack left out (docs/specs/T5.md, section 4). This covers what the
// handlers' own tests (src/sw/*.test.ts) cannot: how sw.ts finds the
// globals and hands them over. Playwright's WebKit runs no push, so the
// shape WebKit gives a declarative push is played here.

import { mkdtempSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { createContext, runInContext } from 'node:vm'
import { build } from 'vite'
import { afterAll, beforeAll, describe, expect, it } from 'vitest'
import { buildId } from './buildId.ts'

const ORIGIN = 'https://notify.example.com'
const ID = 'testbuild1'
const TOKEN = 'AAAAAAAAAAAAAAAAAAAAAA'
const WEBKIT_REFUSAL = 'Call to showNotification() while handling a `push` event did not include NotificationOptions that specify a valid defaultAction url'

let code = ''
let buildJson: { fileName: string; source: unknown } | undefined
const out = mkdtempSync(join(tmpdir(), 'skirl-sw-bundle-'))

beforeAll(async () => {
  const res = await build({
    configFile: false,
    logLevel: 'silent',
    root: fileURLToPath(new URL('..', import.meta.url)),
    publicDir: false,
    define: { __SKIRL_BUILD__: JSON.stringify(ID) },
    plugins: [buildId(ID)],
    build: {
      write: false,
      outDir: out,
      emptyOutDir: false,
      minify: false,
      rolldownOptions: {
        input: { sw: fileURLToPath(new URL('../src/sw.ts', import.meta.url)) },
        output: { entryFileNames: 'sw.js' },
      },
    },
  })
  const files = (Array.isArray(res) ? res : [res]).flatMap((r) => ('output' in r ? r.output : []))
  const sw = files.find((f) => f.fileName === 'sw.js')
  if (sw?.type !== 'chunk') throw new Error('no sw.js in the bundle')
  code = sw.code
  const asset = files.find((f) => f.fileName === 'build.json')
  buildJson = asset?.type === 'asset' ? { fileName: asset.fileName, source: asset.source } : undefined
}, 60_000)

afterAll(() => rmSync(out, { recursive: true, force: true }))

type Event = Record<string, unknown> & { waits: Promise<unknown>[] }

type Options = { Notification?: boolean; badge?: boolean; getNotifications?: boolean; clients?: boolean; declarative?: boolean }

/** sw.js, run in a scope with the globals options names (all of them by default). */
function worker(o: Options = {}) {
  const on = { Notification: true, badge: true, getNotifications: true, clients: true, ...o }
  const listeners = new Map<string, (e: Event) => void>()
  const log: string[] = []
  const posted: { url: string; body: unknown; keepalive?: boolean; credentials?: string }[] = []
  const g: Record<string, unknown> = {
    URL,
    Request,
    Response,
    Headers,
    AbortSignal,
    DOMException,
    atob,
    setTimeout,
    clearTimeout,
    location: { origin: ORIGIN, protocol: 'https:' },
    addEventListener: (type: string, fn: (e: Event) => void) => listeners.set(type, fn),
    skipWaiting: async () => undefined,
    caches: { open: async () => ({ add: async () => undefined, put: async () => undefined, match: async () => undefined }), keys: async () => [], match: async () => undefined },
    navigator: { userAgent: 'Mozilla/5.0 (iPhone; CPU iPhone OS 26_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.0 Mobile/15E148 Safari/604.1' },
    registration: {
      showNotification: async (title: string, options?: { navigate?: string }) => {
        log.push(`show ${title}`)
        // WebKit, while a declarative push is handled (T5 research).
        if (on.declarative && !options?.navigate) throw new TypeError(WEBKIT_REFUSAL)
      },
    },
  }
  // fetch, as a browser has it: called on anything but the global scope, "Illegal invocation".
  g.fetch = function (this: unknown, url: string, init: RequestInit = {}) {
    if (typeof this === 'object' && this !== null && 'keepalive' in this) throw new TypeError('Illegal invocation')
    log.push(`fetch ${url}`)
    posted.push({ url, body: typeof init.body === 'string' ? JSON.parse(init.body) : undefined, keepalive: init.keepalive, credentials: init.credentials })
    return Promise.resolve(new Response(null, { status: 204 }))
  }
  g.self = g
  if (on.Notification) g.Notification = class Notification {}
  // In a declarative push, WebKit records the badge and never settles the promise (T5 research).
  if (on.badge) (g.navigator as Record<string, unknown>).setAppBadge = (n: number) => (log.push(`badge ${n}`), new Promise(() => undefined))
  if (on.getNotifications) (g.registration as Record<string, unknown>).getNotifications = async () => []
  if (on.clients) g.clients = { matchAll: async () => [], openWindow: async () => null, claim: async () => undefined }
  runInContext(code, createContext(g))
  const dispatch = async (type: string, fields: Record<string, unknown>) => {
    const e: Event = { ...fields, waits: [], waitUntil: (p: Promise<unknown>) => e.waits.push(p) }
    listeners.get(type)?.(e)
    let timer: ReturnType<typeof setTimeout> | undefined
    const held = new Promise((_, reject) => {
      timer = setTimeout(() => reject(new Error(`the ${type} event was still held after 2 s`)), 2000)
    })
    try {
      await Promise.race([Promise.all(e.waits), held])
    } finally {
      clearTimeout(timer)
    }
  }
  return { log, posted, dispatch }
}

const notification = {
  title: 'Mail server down',
  body: 'SMTP port 25 not responding',
  navigate: `${ORIGIN}/m/abcdefghijkl`,
  tag: 't3:abcdefghijkl',
  silent: false,
  mutable: true,
  data: { skirl: { v: 1, id: 'abcdefghijkl', topic: 'alerts', priority: 5, time: 1795600000, receipt: TOKEN, unread: 3 } },
}
const payload = JSON.stringify({ web_push: 8030, mutable: true, notification })

describe('the built service worker', () => {
  it('a classic push: the receipt first, with its build, then the notification', async () => {
    const w = worker()
    await w.dispatch('push', { data: { text: () => payload } })
    expect(w.log[0]).toBe(`fetch /api/v1/receipts/${TOKEN}`)
    expect(w.posted).toEqual([{ url: `/api/v1/receipts/${TOKEN}`, body: { build: ID }, keepalive: true, credentials: 'omit' }])
    expect(w.log).toContain('show Mail server down')
  })

  it('a classic push with Notification, setAppBadge, getNotifications and clients all missing: receipt and notification', async () => {
    const w = worker({ Notification: false, badge: false, getNotifications: false, clients: false })
    await w.dispatch('push', { data: { text: () => payload } })
    expect(w.posted).toEqual([{ url: `/api/v1/receipts/${TOKEN}`, body: { build: ID }, keepalive: true, credentials: 'omit' }])
    expect(w.log).toContain('show Mail server down')
  })

  it("WebKit's declarative push (data null, the Notification it made): receipt with the build, nothing shown, not held by the badge", async () => {
    const w = worker({ declarative: true })
    await w.dispatch('push', { data: null, notification })
    expect(w.posted).toEqual([{ url: `/api/v1/receipts/${TOKEN}`, body: { build: ID }, keepalive: true, credentials: 'omit' }])
    expect(w.log.filter((l) => l.startsWith('show'))).toEqual([])
    expect(w.log).toContain('badge 3')
  })

  it('answers skirl-version with its build on the port it came with', async () => {
    const w = worker()
    const answers: unknown[] = []
    await w.dispatch('message', { data: { type: 'skirl-version' }, ports: [{ postMessage: (m: unknown) => answers.push(m) }] })
    expect(answers).toEqual([{ build: ID }])
  })

  it('writes the same build to build.json, outside assets/ and its hashes', () => {
    expect(buildJson).toEqual({ fileName: 'build.json', source: JSON.stringify({ build: ID }) })
    expect(code).toContain(JSON.stringify(ID))
  })
})
