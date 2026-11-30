// SPDX-License-Identifier: AGPL-3.0-only

// Every address a tapped notification can open (SEC3, E1), for
// tools/appLinks.test.ts. Each push the server sends (api/fixtures/
// pushLinks.json, written by internal/push/links_test.go) goes to the
// service worker's own code (sw/handle.ts) as a classic push and as a
// declarative one. Every notification it shows, and the one the browser
// shows for a declarative push, is tapped (sw/click.ts): itself and each
// of its buttons, with no window of the app open and with one. A
// declarative push's navigate, which Safari opens by itself, is taken as
// it is. Then a push that is not Skirl's, and a withdrawal that leaves a
// line in place of a notification.

import PUSH from '../src/api/fixtures/pushLinks.json'
import { onClick } from '../src/sw/click.ts'
import type { Shown, WindowLike } from '../src/sw/env.ts'
import { DeclaredNotification, fake, note } from '../src/sw/fakes.ts'
import { onPush, type PushInput } from '../src/sw/handle.ts'

export type Opened = { from: string; link: string }

type Payload = { notification?: { navigate?: string; tag?: string; data?: unknown }; skirl?: { withdraw?: { tag: string }[] } }

/** The worker's globals, answering as the server would: the message and its http action, who is signed in, receipts. */
function worker(notes: Shown[] = []) {
  const f = fake(notes)
  f.env.fetch = async (url) => {
    const m = /^\/api\/v1\/messages\/([^/]+)$/.exec(url)
    if (m) {
      const actions = [{ id: 'h1', action: 'http', label: 'Silence', url: 'https://alerts.example.com/silence', method: 'POST' }]
      return Response.json({ id: decodeURIComponent(m[1]), topic: 'alerts', actions })
    }
    if (url === '/api/v1/auth/me') return Response.json({ id: 1 })
    return new Response(null, { status: 204 })
  }
  return f
}

/** Taps n and each of its buttons, first with no app window open, then with one: what each opens. */
async function taps(from: string, n: { tag: string; data: unknown }, buttons: number): Promise<Opened[]> {
  const out: Opened[] = []
  for (const action of ['', ...Array.from({ length: buttons }, (_, i) => `a${i}`)]) {
    const what = `${from}, ${action ? `button ${action}` : 'the notification'}`
    const none = worker()
    none.env.clients = { matchAll: async () => [], openWindow: async (u) => (none.opened.push(u), null) }
    await onClick({ ...n, close: () => undefined }, action, none.env)
    for (const link of none.opened) out.push({ from: `${what}, no window open`, link })
    const told: string[] = []
    const open = worker()
    const app: WindowLike = { url: `${open.env.origin}/inbox`, postMessage: (m) => told.push((m as { path: string }).path), focus: async () => undefined }
    open.env.clients = { matchAll: async () => [app], openWindow: async (u) => (open.opened.push(u), null) }
    await onClick({ ...n, close: () => undefined }, action, open.env)
    for (const link of [...told, ...open.opened]) out.push({ from: `${what}, the app open`, link })
  }
  return out
}

/** What a push shows, as the worker shows it. */
async function shows(event: PushInput, notes: Shown[] = []) {
  const f = worker(notes)
  await onPush(event, f.env)
  return f.shown.map((s) => {
    const o = (s.options ?? {}) as { tag?: string; data?: unknown; actions?: unknown[] }
    return { title: s.title, tag: o.tag ?? '', data: o.data, buttons: o.actions?.length ?? 0 }
  })
}

export async function notificationLinks(): Promise<Opened[]> {
  const out: Opened[] = []
  // The notifications shown so far, as getNotifications would list them.
  const left: Shown[] = []
  for (const c of PUSH.cases) {
    const text = JSON.stringify(c.payload)
    const n = (c.payload as Payload).notification
    if (n?.navigate) out.push({ from: `${c.case}: its navigate, which Safari opens itself`, link: n.navigate })
    // A withdrawal leaves its line in place of the last notification of the
    // site: shown with only that one, for each sequence it withdraws.
    const each = (c.payload as Payload).skirl?.withdraw?.map((w) => left.filter((l) => l.tag === w.tag)) ?? [[...left]]
    for (const notes of each) {
      for (const s of await shows({ data: { text: () => text } }, notes)) {
        out.push(...(await taps(`${c.case} (classic push${notes.length && each.length > 1 ? `, in place of ${notes[0].tag}` : ''})`, s, s.buttons)))
        left.push(note(s.tag, s.data, []))
      }
    }
    if (n) {
      // Declarative: the browser shows n itself; the worker only gets the tap.
      const shown = await shows({ data: null, notification: new DeclaredNotification(n) })
      if (shown.length > 0) throw new Error(`${c.case}: the worker showed a notification for a declarative push`)
      out.push(...(await taps(`${c.case} (declarative push, as the browser shows it)`, { tag: n.tag ?? '', data: n.data }, 0)))
    }
  }
  for (const s of await shows({ data: { text: () => 'not a push of Skirl’s' } })) out.push(...(await taps('a push that is not Skirl’s', s, s.buttons)))
  return out
}
