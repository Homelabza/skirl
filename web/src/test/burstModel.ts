// SPDX-License-Identifier: AGPL-3.0-only

// The burst model (docs/specs/RC6.md, section 2): Skirl's server as one
// signed-in person's tabs meet it while a sender publishes, with the clock
// driven by Vitest's fake timers. What it models, and from where:
//
// - The request allowance: ratelimit.DefaultConfig's signed-in class, one
//   bucket per person (internal/api/access.go, Visitor{UserID}) shared by
//   all their tabs: 600 at once, one back every 500 ms. A refused request
//   costs nothing (ratelimit.take cancels its reservation) and is answered
//   429 with Retry-After in whole seconds, rounded up (internal/api/errors.go
//   writeError), code 42901. The stream's own request (GET /api/v1/events)
//   takes one too (native()).
// - The change events of internal/api/live.go: per key, the first at once
//   and at most one more per second (liveNotifier). One message to a topic
//   with four of the person's devices, all confirming, makes: "messages" to
//   the admins (publish.go fanOut); "deliveries" for the person and for the
//   admins once when the deliveries are made (push.go), once per push sent
//   (send.go run) and once per receipt (push.go Receipt): nine of each, which
//   the window turns into two. The person is the admin, so each of their
//   streams hears "deliveries" twice a window (both keys).
// - The message itself on every stream of the person (they are subscribed),
//   after it is stored: an answer computed before it was stored lacks it.
//
// - Repeats groups (RC7; internal/store/groups.go): a message with a title
//   joins the open group of its title (the quiet time 15 minutes, the
//   longest life 4 hours) and carries it; a list shows a group as one row,
//   its newest, and the topic's unread counts a group once.
//
// Assumed, where the server's timing is not fixed: every answer takes
// `latency` (100 ms: a server behind a tunnel); the four pushes are sent
// 20 to 50 ms after the message and confirmed 300 to 900 ms after it (a
// phone's worker); the sender is not the person (its sends are not in the
// bucket; a sender using the person's own token adds one per message).

import { InfiniteQueryObserver, type QueryClient, QueryObserver } from '@tanstack/react-query'
import type { Message } from '../api/types.ts'

export const BURST = 600
export const REFILL_MS = 500
export const WINDOW_MS = 1000

/** A request as the server saw it: when it came, from which tab, its answer, and the Retry-After (s) of a refusal. */
export type Entry = { t: number; tab: string; method: string; path: string; status: number; retry: number }

/** The person's request bucket, as golang.org/x/time/rate keeps it. */
export class Bucket {
  private tokens = BURST
  private at: number
  constructor(now: number) {
    this.at = now
  }
  level(now: number): number {
    return Math.min(BURST, this.tokens + (now - this.at) / REFILL_MS)
  }
  /** Takes one, or says how long until one is there (ms). */
  take(now: number): number {
    this.tokens = this.level(now)
    this.at = now
    if (this.tokens >= 1) {
      this.tokens -= 1
      return 0
    }
    return (1 - this.tokens) * REFILL_MS
  }
}

type Listener = (e: { data: string }) => void

/** An EventSource as events.ts uses one. */
export class FakeStream {
  readonly CONNECTING = 0
  readonly OPEN = 1
  readonly CLOSED = 2
  readyState = 0
  onerror: (() => void) | null = null
  private listeners = new Map<string, Listener[]>()
  private readonly server: BurstServer
  readonly tab: string
  constructor(server: BurstServer, tab: string) {
    this.server = server
    this.tab = tab
    const refused = server.take(tab, 'GET', '/api/v1/events')
    setTimeout(() => {
      if (this.readyState === this.CLOSED) return
      if (refused) {
        this.readyState = this.CLOSED
        this.onerror?.()
        return
      }
      this.readyState = this.OPEN
      server.streams.add(this)
      this.emit('hello', {})
    }, server.latency)
  }
  addEventListener(name: string, fn: Listener) {
    this.listeners.set(name, [...(this.listeners.get(name) ?? []), fn])
  }
  emit(name: string, data: unknown) {
    if (this.readyState !== this.OPEN) return
    for (const fn of this.listeners.get(name) ?? []) fn({ data: JSON.stringify(data) })
  }
  close() {
    this.readyState = this.CLOSED
    this.server.streams.delete(this)
  }
}

/** What each answer is as of: how many changes of its kind the server had made when it computed it. */
type Kind = 'messages' | 'deliveries'

export class BurstServer {
  readonly bucket: Bucket
  readonly log: Entry[] = []
  readonly streams = new Set<FakeStream>()
  readonly messages: Message[] = []
  /** When each change of a kind was made. */
  readonly changes: Record<Kind, number[]> = { messages: [], deliveries: [] }
  readonly levels: { t: number; level: number }[] = []
  private pending = new Map<string, boolean>()
  private seq = 0
  readonly latency: number
  /** Whether a message makes the change events it makes on the server; off, only the message itself reaches the streams. */
  readonly changeEvents: boolean

  constructor(latency = 100, changeEvents = true) {
    this.latency = latency
    this.changeEvents = changeEvents
    this.bucket = new Bucket(Date.now())
  }

  /** What a list shows (RC7): a group as one row, its newest; newest first. */
  rows(): Message[] {
    const out: Message[] = []
    const seen = new Set<number>()
    for (let i = this.messages.length - 1; i >= 0; i--) {
      const m = this.messages[i]
      const g = m.group?.seq
      if (g !== undefined && seen.has(g)) continue
      if (g !== undefined) seen.add(g)
      out.push(g !== undefined ? { ...m, group: this.groupOf(g) } : m)
    }
    return out
  }

  /** A group as it is now. */
  private groupOf(seq: number): NonNullable<Message['group']> {
    const ms = this.messages.filter((m) => m.group?.seq === seq)
    return { seq, count: ms.length, first: ms[0].time, last: ms[ms.length - 1].time }
  }

  /** Records a request and takes it from the bucket; returns the Retry-After (s) of a refusal, else 0. */
  take(tab: string, method: string, path: string): number {
    const now = Date.now()
    const wait = this.bucket.take(now)
    const retry = wait > 0 ? Math.ceil(wait / 1000) : 0
    this.log.push({ t: now, tab, method, path, status: retry ? 429 : 200, retry })
    return retry
  }

  /** The transport of one tab's api client (client.ts sendWith). */
  sender(tab: string) {
    return (url: string, init: RequestInit): Promise<Response> => {
      const method = init.method ?? 'GET'
      const path = url.replace(/^\/api\/v1/, '')
      const retry = this.take(tab, method, path.split('?')[0])
      const body = retry ? { code: 42901, http: 429, error: 'limit reached: too many requests' } : this.answer(path)
      return new Promise((resolve, reject) => {
        const signal = init.signal
        const done = setTimeout(() => {
          signal?.removeEventListener('abort', onAbort)
          const headers: Record<string, string> = { 'Content-Type': 'application/json' }
          if (retry) headers['Retry-After'] = String(retry)
          resolve(new Response(JSON.stringify(body), { status: retry ? 429 : 200, headers }))
        }, this.latency)
        const onAbort = () => {
          clearTimeout(done)
          reject(new DOMException('The operation was aborted.', 'AbortError'))
        }
        if (signal?.aborted) onAbort()
        else signal?.addEventListener('abort', onAbort)
      })
    }
  }

  /** Someone else of the same person's (a script with their token, another device) takes what is left. */
  drain() {
    while (this.bucket.take(Date.now()) === 0) {
      /* taken */
    }
  }

  stream(tab: string): FakeStream {
    return new FakeStream(this, tab)
  }

  /** The answer to a GET, computed when the request arrives. */
  answer(path: string): unknown {
    const m = this.changes.messages.length
    const d = this.changes.deliveries.length
    const asOf = { messages: m, deliveries: d }
    const [route, query = ''] = path.split('?')
    // Nothing is read here: every row is unread, and a group counts once.
    const topic = { name: 'wazuh', display_name: '', visibility: 'private', retention_days: 7, created_at: 0, can_read: true, can_publish: true, subscribed: true, unread: this.rows().length, unread_urgent: 0, last_message_time: 0, muted_until: 0, min_priority: 1, can_manage: true, devices: 4, asOf }
    switch (route) {
      case '/setup/state':
        return { needs_admin: false, completed: true, step: 3, settings: { base_url: { value: 'https://skirl.example' }, completed_at: 1 } }
      case '/auth/me':
        return { id: 1, username: 'owner', display_name: 'Owner', role: 'admin', can_create_topics: true, created_at: 0, disabled: false }
      case '/topics':
        return [topic]
      case '/topics/wazuh':
        return topic
      case '/messages': {
        const limit = Number(new URLSearchParams(query).get('limit') ?? 50)
        return { messages: this.rows().slice(0, limit), next: '', asOf }
      }
      case '/devices':
        return [1, 2, 3, 4].map((id) => ({ id, label: `Phone ${id}`, state: 'receiving', endpoint_hash: `h${id}`, asOf }))
      case '/admin/devices':
        return { rows: [], devices: 4, people: 1, not_receiving: 0, by_state: {}, asOf }
      case '/admin/diagnostics':
        return { last: null, running: false, asOf }
      case '/admin/deliveries/recent':
        return [{ id: `m${m}`, topic: 'wazuh', time: 0, counts: {}, total: 4, not_received: [], asOf }]
      case '/admin/overview':
        return { users: 1, topics: 1, devices: {}, messages_24h: m, messages_7d: m, deliveries_24h: {}, deliveries_7d: {}, busiest: [], asOf }
      default:
        return {}
    }
  }

  /** internal/api/live.go liveNotifier.notify, delivering to every stream of the person. */
  private notify(key: string, what: string) {
    if (this.pending.has(key)) {
      this.pending.set(key, true)
      return
    }
    this.pending.set(key, false)
    for (const s of this.streams) s.emit('changed', { what })
    setTimeout(() => {
      const again = this.pending.get(key)
      this.pending.delete(key)
      if (again) this.notify(key, what)
    }, WINDOW_MS)
  }

  private deliveriesChanged() {
    this.changes.deliveries.push(Date.now())
    this.notify('user:deliveries', 'deliveries')
    this.notify('admins:deliveries', 'deliveries')
  }

  /** One message to the topic with four devices, all confirming; with a title, it joins its title's open group (RC7). */
  publish(text: string, title?: string) {
    const seq = ++this.seq
    const time = Math.floor(Date.now() / 1000)
    const m: Message = { id: `m${seq}`, sequence_id: `m${seq}`, seq, time, event: 'message', topic: 'wazuh', message: text, read: false }
    if (title) {
      m.title = title
      const newest = [...this.messages].reverse().find((x) => x.title === title && x.group)
      const open = newest?.group && time - newest.time < 15 * 60 && time - this.groupOf(newest.group.seq).first < 4 * 3600
      m.group = { seq: open ? newest.group!.seq : seq, count: 1, first: time, last: time }
    }
    this.messages.push(m)
    if (m.group) m.group = this.groupOf(m.group.seq)
    this.changes.messages.push(Date.now())
    for (const s of this.streams) s.emit('message', m)
    if (!this.changeEvents) return
    this.notify('admins:messages', 'messages')
    setTimeout(() => this.deliveriesChanged(), 5)
    for (let i = 0; i < 4; i++) {
      setTimeout(() => this.deliveriesChanged(), 20 + 10 * i) // the push sent
      setTimeout(() => this.deliveriesChanged(), 300 + 200 * i) // its receipt
    }
  }

  /** Samples the bucket every 10 s from now until stopped. */
  sampleLevels(every = 10_000): () => void {
    const tick = () => this.levels.push({ t: Date.now(), level: Math.floor(this.bucket.level(Date.now())) })
    tick()
    const id = setInterval(tick, every)
    return () => clearInterval(id)
  }
}

/** The pages of the model and the queries each mounts (as measured in a browser: see the test). */
export type PageName = 'topic' | 'diagnostics' | 'overview'

export type TabModules = {
  client: typeof import('../api/client.ts')
  queryClient: typeof import('../api/queryClient.ts')
  events: typeof import('../api/events.ts')
  queries: typeof import('../api/queries.ts')
  push: typeof import('../api/push.ts')
  setup: typeof import('../api/setup.ts')
  manage: typeof import('../api/manage.ts')
}

/** One tab's own copy of the app's modules, as a browser tab has. */
export async function tabModules(reset: () => void): Promise<TabModules> {
  reset()
  return {
    client: await import('../api/client.ts'),
    queryClient: await import('../api/queryClient.ts'),
    events: await import('../api/events.ts'),
    queries: await import('../api/queries.ts'),
    push: await import('../api/push.ts'),
    setup: await import('../api/setup.ts'),
    manage: await import('../api/manage.ts'),
  }
}

/** A document whose visibility the test sets. */
export class FakeDocument extends EventTarget {
  visibilityState: DocumentVisibilityState = 'visible'
  show(state: DocumentVisibilityState) {
    this.visibilityState = state
    this.dispatchEvent(new Event('visibilitychange'))
  }
}

export type Tab = { name: string; page: PageName; qc: QueryClient; doc: FakeDocument; close: () => void }

/** Opens a tab on a page: its queries mounted, its stream opened once the person is known (Shell, AdminShell). */
export async function openTab(server: BurstServer, name: string, page: PageName, mods: TabModules): Promise<Tab> {
  const { queries: q, push, setup, manage } = mods
  mods.client.sendWith(server.sender(name))
  const qc = mods.queryClient.newQueryClient()
  const doc = new FakeDocument()
  // Each hook a page mounts, with its options: Root's setup state, the
  // frame's person; this browser's device row (usePush, usePushSync,
  // useClientReport) and the Admin count (useAdminCount), both for a count
  // only (background); then the page's own.
  const opts: object[] = [q.setupQuery(), q.meQuery(), push.devicesQuery(true, true), setup.diagnosticsQuery(true, true), setup.adminDevicesQuery(true, true)]
  if (page === 'topic') opts.push(q.topicsQuery(), q.topicQuery('wazuh'))
  if (page === 'diagnostics') opts.push(setup.diagnosticsQuery(), setup.adminDevicesQuery(), setup.recentQuery())
  if (page === 'overview') opts.push(manage.overviewQuery(), setup.diagnosticsQuery(), setup.adminDevicesQuery())
  const stops: (() => void)[] = []
  for (const o of opts) stops.push(new QueryObserver(qc, o as never).subscribe(() => {}))
  if (page === 'topic') stops.push(new InfiniteQueryObserver(qc, q.messagesQuery({ topic: 'wazuh' }) as never).subscribe(() => {}))
  let closeStream = () => {}
  const me = new QueryObserver(qc, q.meQuery())
  const started = new Promise<void>((resolve) => {
    const stop = me.subscribe((r) => {
      if (!r.isSuccess) return
      stop()
      closeStream = mods.events.openStream(qc, { open: () => server.stream(name) as unknown as EventSource, doc })
      resolve()
    })
  })
  void started
  return {
    name,
    page,
    qc,
    doc,
    close: () => {
      closeStream()
      for (const s of stops) s()
    },
  }
}
