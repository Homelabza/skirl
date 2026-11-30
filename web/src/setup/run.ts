// SPDX-License-Identifier: AGPL-3.0-only

// Running the connection checks: the probe, the WebSocket echo and the
// two-event stream, each limited to 5 seconds. The decisions are in
// checks.ts.

import { api } from '../api/client.ts'
import {
  checkAddress,
  checkClock,
  checkHost,
  checkHttps,
  checkScheme,
  checkStream,
  checkVisitor,
  checkWebSocket,
  type Probe,
  type Result,
  type StreamTiming,
  type View,
} from './checks.ts'
import { guessProxy, type ProxyKind } from './proxy.ts'

const LIMIT = 5000

export function currentView(): View {
  const l = window.location
  return { protocol: l.protocol, host: l.host, hostname: l.hostname, origin: l.origin, secure: window.isSecureContext }
}

export type ProbeAnswer = { probe: Probe; server: string | null; via: string | null; sentAt: number; gotAt: number }

/** What the server saw of this request, and the response headers a proxy adds. */
export async function runProbe(): Promise<ProbeAnswer> {
  const sentAt = Date.now()
  const res = await fetch('/api/v1/setup/probe', { credentials: 'same-origin', cache: 'no-store', signal: AbortSignal.timeout(LIMIT) })
  if (!res.ok) throw new Error(`probe answered ${res.status}`)
  const probe = (await res.json()) as Probe
  return { probe, server: res.headers.get('Server'), via: res.headers.get('Via'), sentAt, gotAt: Date.now() }
}

/** Opens /setup/ws, sends one text frame and waits for the echo. */
export function runWebSocket(): Promise<boolean> {
  return new Promise((resolve) => {
    const l = window.location
    const nonce = `skirl-${Math.random().toString(36).slice(2)}`
    let done = false
    let ws: WebSocket
    const finish = (ok: boolean) => {
      if (done) return
      done = true
      clearTimeout(timer)
      try {
        ws.close()
      } catch {
        /* already closed */
      }
      resolve(ok)
    }
    const timer = setTimeout(() => finish(false), LIMIT)
    try {
      ws = new WebSocket(`${l.protocol === 'https:' ? 'wss:' : 'ws:'}//${l.host}/api/v1/setup/ws`)
    } catch {
      finish(false)
      return
    }
    ws.onopen = () => ws.send(nonce)
    ws.onmessage = (e) => finish(e.data === nonce)
    ws.onerror = () => finish(false)
    ws.onclose = () => finish(false)
  })
}

/** Opens /setup/sse and times its two events. */
export function runStream(): Promise<StreamTiming> {
  return new Promise((resolve) => {
    const start = performance.now()
    const times: number[] = []
    const es = new EventSource('/api/v1/setup/sse')
    const finish = (t: StreamTiming) => {
      clearTimeout(timer)
      es.close()
      resolve(t)
    }
    const timer = setTimeout(() => finish(null), LIMIT)
    es.addEventListener('probe', () => {
      times.push(performance.now() - start)
      if (times.length === 2) finish({ first: times[0], second: times[1] })
    })
    es.onerror = () => {
      // The stream ends after the second event; before that an error is a failure.
      if (times.length < 2) finish(null)
    }
  })
}

export type Connection = { results: Result[]; proxy: ProxyKind; probe: ProbeAnswer | null; clock: Result | null }

/** Runs the connection checks of wizard step 3 (and the clock, for step 4). */
export async function runConnectionChecks(baseURL: string): Promise<Connection> {
  const view = currentView()
  const [probe, ws, stream] = await Promise.all([runProbe().catch(() => null), runWebSocket(), runStream()])
  const results: Result[] = [checkHttps(view), checkAddress(view, baseURL)]
  if (probe) {
    results.push(checkHost(view, probe.probe), checkScheme(view, probe.probe), checkVisitor(view, probe.probe))
  } else {
    const found = 'The server did not answer the test request.'
    for (const id of ['host', 'scheme', 'visitor-address'] as const) results.push({ id, status: 'fail', found })
  }
  results.push(checkWebSocket(ws), checkStream(stream))
  const clock = probe ? checkClock(probe.probe.server_time * 1000, (probe.sentAt + probe.gotAt) / 2) : null
  return { results, proxy: probe ? guessProxy(probe.probe, probe) : 'unknown', probe, clock }
}

/** "Trust this proxy": proxy mode on, with the remote added when it is not covered. */
export async function trustProxy(p: Probe, trustedList: string[], confirmPublic: boolean) {
  const list = p.proxy_trusts_remote || !p.remote ? trustedList : [...trustedList, p.remote]
  return api<unknown>('/setup/proxy', { method: 'PUT', body: { enabled: true, trusted: list, confirm_public: confirmPublic } })
}
