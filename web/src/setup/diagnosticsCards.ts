// SPDX-License-Identifier: AGPL-3.0-only

// The cards of the Diagnostics page: each the worst of the checks behind
// it, server checks (SERVER_CHECKS says which card each is behind) and the
// connection checks this browser ran.

import type { AdminDeviceRow, CheckStatus, ServerCheck } from '../api/types.ts'
import type { CheckId, Result } from './checks.ts'
import { looksDirect, PROXY_NAMES } from './proxy.ts'
import type { Connection } from './run.ts'
import { type CardId, needsAttention, SERVER_CHECKS } from './serverChecks.ts'

const ORDER: Record<CheckStatus, number> = { pass: 0, skipped: 1, warn: 2, fail: 3 }

export function worst(statuses: CheckStatus[]): CheckStatus | 'running' {
  if (statuses.length === 0) return 'running'
  return statuses.reduce((a, b) => (ORDER[b] > ORDER[a] ? b : a), 'pass' as CheckStatus)
}

export type Card = {
  id: CardId
  label: string
  status: CheckStatus | 'running'
  title: string
  sub: string
  browser: Result[]
  server: ServerCheck[]
}

/** Where the page is: whether it is on HTTPS, and its host name. */
export type Here = { https: boolean; hostname: string }

function pick(conn: Connection | null, ids: CheckId[]): Result[] {
  return conn ? conn.results.filter((r) => ids.includes(r.id)) : []
}

const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`

/**
 * The cards. checks is the run shown as current (serverVerdict's), or null
 * while there is none: running says whether one is under way. rows, the
 * devices list, adds to the Devices card how many devices need to open
 * Skirl once to update (docs/specs/T5.md).
 */
export function cardsOf(conn: Connection | null, checks: ServerCheck[] | null, running: boolean, here: Here, rows: AdminDeviceRow[] = []): Card[] {
  const behind = (card: CardId) => checks?.filter((c) => SERVER_CHECKS[c.id]?.card === card) ?? []
  const byId = (id: ServerCheck['id']) => checks?.find((c) => c.id === id)
  const waiting = running ? 'Checking…' : 'Not checked'
  const db = behind('database')
  const https = pick(conn, ['https', 'scheme', 'address'])
  const live = pick(conn, ['websocket', 'stream', 'host', 'visitor-address'])
  // Whom the server believes forwarded addresses from (trusted-proxies),
  // and what the request limit refused (requests, RC6).
  const liveServer = behind('live')
  const push = behind('push')
  const clock = conn?.clock ? [conn.clock] : []
  const devices = behind('devices')
  const deliveries = behind('deliveries')
  const httpsSt = worst(https.map((r) => r.status))
  const liveBrowserSt = worst(live.map((r) => r.status))
  const trustsTooMuch = liveServer.some((c) => c.id === 'trusted-proxies' && needsAttention(c))
  const refusedReqs = liveServer.find((c) => c.id === 'requests' && needsAttention(c))
  // The browser's checks still running: the card waits for them, unless
  // the server's already say what is wrong.
  const liveSt = liveBrowserSt === 'running' && !liveServer.some(needsAttention) ? 'running' : worst([...live, ...liveServer].map((r) => r.status))
  const pushSt = worst([...push, ...clock].map((r) => r.status))
  const dbSt = worst(db.map((c) => c.status))
  const devSt = worst(devices.map((c) => c.status))
  const delSt = worst(deliveries.map((c) => c.status))
  const direct = conn?.probe ? looksDirect(conn.probe.probe, conn.probe) : false
  const proxyName = conn ? (conn.proxy === 'unknown' ? 'the proxy' : PROXY_NAMES[conn.proxy]) : ''
  const dc = byId('devices')?.counts ?? {}
  const untied = byId('device-sign-ins')?.counts?.untied
  // The card speaks for the deliveries check; an admin's tool refused on a
  // member's topic (admin-sends) takes its title when that is all that is wrong.
  const refused = byId('admin-sends')
  const delOwnSt = worst(deliveries.filter((c) => c.id === 'deliveries').map((c) => c.status))
  const delivered =
    refused && needsAttention(refused) && (delOwnSt === 'pass' || delOwnSt === 'skipped')
      ? { title: "Refused on a member's topic", sub: plural(Object.keys(refused.counts ?? {}).length, 'topic', 'topics') + " an admin's tool sends to" }
      : deliveriesCard(delSt === 'warn' && delOwnSt !== 'warn' ? delOwnSt : delSt, byId('deliveries')?.counts ?? {}, waiting)
  return [
    {
      id: 'database',
      label: 'Database',
      status: dbSt,
      title: dbSt === 'pass' ? 'Writable' : dbSt === 'running' ? waiting : dbSt === 'warn' ? 'Readable by others' : 'Not writable',
      sub: db[0]?.detail ? `${db[0].detail.engine} at ${db[0].detail.location}` : '',
      browser: [],
      server: db,
    },
    {
      id: 'https',
      label: 'HTTPS',
      status: httpsSt,
      title: httpsSt === 'running' ? 'Checking…' : !here.https ? 'Plain HTTP' : httpsSt === 'pass' ? 'Valid certificate' : 'Not passed on',
      sub: here.hostname,
      browser: https,
      server: [],
    },
    {
      id: 'live',
      label: 'Live connection',
      status: liveSt,
      title:
        liveSt === 'running'
          ? 'Checking…'
          : liveBrowserSt !== 'pass' && liveBrowserSt !== 'running'
            ? 'Held back by the proxy'
            : trustsTooMuch
              ? 'Trusts every private network'
              : refusedReqs
                ? 'Requests refused'
                : direct
                  ? 'Direct'
                  : 'Passing through proxy',
      sub:
        liveSt === 'running'
          ? ''
          : refusedReqs && !trustsTooMuch && (liveBrowserSt === 'pass' || liveBrowserSt === 'running')
            ? refusedSub(refusedReqs.counts ?? {})
            : direct
              ? 'WebSocket and streaming, no proxy'
              : `WebSocket via ${proxyName}`,
      browser: live,
      server: liveServer,
    },
    {
      id: 'push',
      label: 'Push',
      status: pushSt,
      title: pushSt === 'running' || !byId('push-keys') ? waiting : byId('push-keys')?.status === 'pass' ? 'Keys in place' : 'Keys not usable',
      sub: byId('push-reach')?.services?.every((s) => s.ok) ? 'Apple, Google and Mozilla reachable' : (byId('push-reach')?.found ?? ''),
      browser: clock,
      server: push,
    },
    {
      id: 'devices',
      label: 'Devices',
      status: devSt,
      title:
        devSt === 'running'
          ? waiting
          : devSt === 'fail'
            ? 'Not checked'
            : (dc.not_receiving ?? 0) > 0
            ? plural(dc.not_receiving, 'person not receiving', 'people not receiving')
            : (dc.failing ?? 0) > 0
              ? plural(dc.failing, 'device not receiving', 'devices not receiving')
              : (dc.handler_errors ?? 0) > 0
                ? plural(dc.handler_errors, "device where Skirl's code failed", "devices where Skirl's code failed")
                : (dc.needs_test ?? 0) > 0
                  ? plural(dc.needs_test, 'device needs a test', 'devices need a test')
                  : (untied ?? 0) > 0
                    ? plural(untied ?? 0, 'device needs Skirl opened once', 'devices need Skirl opened once')
                    : 'Everyone receiving',
      // A list that could not be read counts nothing (RC1: it said "Everyone receiving").
      sub: devSt === 'running' ? '' : devSt === 'fail' ? 'The device list could not be read' : `${dc.receiving ?? 0} receiving, ${dc.waiting ?? 0} waiting, ${dc.failing ?? 0} failing${toUpdate(rows)}`,
      browser: [],
      server: devices,
    },
    {
      id: 'deliveries',
      label: 'Deliveries',
      status: delSt,
      ...delivered,
      browser: [],
      server: deliveries,
    },
  ]
}

/** Whose requests a kind of the requests check's counts is (internal/diagnostics/requests.go), for the card. */
const REFUSED: Record<string, string> = { reads: "Skirl's own pages", writes: "changes in Skirl's pages", token: 'tokens', password: 'passwords' }

/**
 * The Live connection card's second line when the request limit refused a
 * signed-in person's requests: "120 in the last hour, mostly Skirl's own
 * pages", from the check's counts.
 */
export function refusedSub(counts: Record<string, number>): string {
  const total = Object.values(counts).reduce((a, n) => a + n, 0)
  const main = Object.keys(REFUSED).reduce((a, k) => ((counts[k] ?? 0) > (counts[a] ?? 0) ? k : a))
  return `${total} in the last hour, mostly ${REFUSED[main]}`
}

/** ", 1 needs to open Skirl once to update", for the Devices card. */
export function toUpdate(rows: AdminDeviceRow[]): string {
  const n = rows.filter((r) => r.needs_update).length
  return n === 0 ? '' : `, ${n} ${n === 1 ? 'needs' : 'need'} to open Skirl once to update`
}

/**
 * The Deliveries card (docs/specs/T4.md, item 5): over the last 24 hours,
 * test notifications included, whether what was sent got through. A quiet
 * server says so plainly; only failures are a problem (the check warns).
 */
export function deliveriesCard(status: CheckStatus | 'running', counts: Record<string, number>, waiting: string): { title: string; sub: string } {
  if (status === 'running') return { title: waiting, sub: '' }
  if (status === 'fail') return { title: 'Not checked', sub: 'The delivery log could not be read' }
  const n = (k: string) => counts[k] ?? 0
  const tried = n('queued') + n('sent') + n('received') + n('failed')
  // Recent deliveries lists messages only: the tests among them are said (RC1).
  const tests = n('tests') === 0 ? '' : `, ${n('tests')} of them ${n('tests') === 1 ? 'a test' : 'tests'}`
  if (n('failed') > 0 && status !== 'pass') return { title: 'Notifications failing', sub: `${n('failed')} of ${tried} failed in the last 24 hours${tests}` }
  // Only notifications given up when Skirl was stopped too long: said, not
  // a warning (SEC3 E3).
  if (n('failed') > 0) return { title: 'Getting through', sub: `${tried} sent, ${n('received')} received, ${n('failed')} given up at a restart${tests}` }
  if (tried > 0) return { title: 'Getting through', sub: `${tried} sent, ${n('received')} received in the last 24 hours${tests}` }
  if (n('skipped') > 0) return { title: 'None sent', sub: `${n('skipped')} skipped in the last 24 hours, none failed` }
  if (n('messages') > 0) return { title: 'None due', sub: `${plural(n('messages'), 'message', 'messages')} in the last 24 hours, no device subscribed` }
  return { title: 'Nothing to send', sub: 'Nothing published in the last 24 hours' }
}

/**
 * The connection checks' sentence on Diagnostics, after the server's: they
 * run in this browser, so Overview has no verdict on them.
 */
export function connectionText(conn: Connection | null, cards: Card[]): string {
  if (!conn) return 'Checking the connection from this browser…'
  const bad = cards.map((c) => ({ label: c.label, n: c.browser.filter(needsAttention).length })).filter((c) => c.n > 0)
  const n = bad.reduce((a, c) => a + c.n, 0)
  if (n === 0) return 'The connection checks from this browser pass.'
  return `${plural(n, 'connection check from this browser needs', 'connection checks from this browser need')} attention: ${bad.map((c) => c.label).join(', ')}.`
}
