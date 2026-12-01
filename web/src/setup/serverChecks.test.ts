// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from 'vitest'
import type { DiagnosticsState, ServerCheck } from '../api/types.ts'
import { cardsOf, connectionText } from './diagnosticsCards.ts'
import type { Connection } from './run.ts'
import { attentionCount, SERVER_CHECKS, serverVerdict, statusLook } from './serverChecks.ts'

// docs/specs/T3.md, item 4: one verdict for Overview, Diagnostics and the
// Admin link (tools/serverChecks.test.ts checks each check has a card).

const here = { https: true, hostname: 'notify.example.com' }
const at = () => Math.floor(Date.now() / 1000) - 60

describe('the verdict both pages show', () => {
  const pass = (id: ServerCheck['id']): ServerCheck => ({ id, status: 'pass', found: '' })
  const all = (Object.keys(SERVER_CHECKS) as ServerCheck['id'][]).map(pass)
  const state = (checks: ServerCheck[], extra: Partial<DiagnosticsState> = {}): DiagnosticsState => ({ last: { at: at(), checks }, running: false, ...extra })
  const now = new Date()

  it('passes when every check passes', () => {
    const v = serverVerdict(state(all), 0, now)
    expect([v.text, v.kind, attentionCount(v)]).toEqual(['The server checks pass.', 'ok', 0])
  })

  it('names the checks that need attention, in the order of the cards', () => {
    const checks = all.map((c) => (c.id === 'deliveries' || c.id === 'database' ? { ...c, status: c.id === 'database' ? ('fail' as const) : ('warn' as const) } : c))
    const v = serverVerdict(state(checks), 2, now)
    expect(v.text).toBe('2 server checks need attention: Database, Deliveries. 2 people are not receiving notifications.')
    expect([v.status, v.kind]).toEqual(['fail', 'failed'])
    expect(attentionCount(v)).toBe(3) // the failing check and the two people
  })

  it('does not count a skipped check', () => {
    const v = serverVerdict(state(all.map((c) => (c.id === 'push-reach' ? { ...c, status: 'skipped' as const } : c))), 0, now)
    expect(v.text).toBe('The server checks pass.')
  })

  it('waits for a run when the last is older than half an hour', () => {
    const old = { last: { at: at() - 3600, checks: all.map((c) => ({ ...c, status: 'fail' as const })) } }
    expect(serverVerdict(state([], { ...old, running: true }), 0, now)).toMatchObject({ checks: null, text: 'Checking the server…', status: 'skipped', kind: 'warning' })
    expect(serverVerdict(state([], { ...old, running: false }), 0, now).text).toMatch(/^The last server checks are from .*: run them again to see how it is now\.$/)
    expect(attentionCount(serverVerdict(state([], { ...old, running: true }), 0, now))).toBe(0)
    expect(serverVerdict({ last: null, running: false }, 0, now).text).toBe('The server checks have not run yet.')
  })
})

// The polish list before 1.0.0: a person not receiving was a red cross on
// Overview and an amber triangle on the Devices card. One function draws
// both (statusLook), here in every state the Devices card has.
describe('a status, drawn', () => {
  it('has one icon and mark for each status', () => {
    expect(statusLook('pass')).toEqual({ icon: 'ok', problem: false })
    expect(statusLook('warn')).toEqual({ icon: 'warning', problem: true })
    expect(statusLook('fail')).toEqual({ icon: 'failed', problem: true })
    expect(statusLook('skipped')).toEqual({ icon: 'warning', problem: false })
    expect(statusLook('running')).toBeNull()
  })

  it('the same on Overview and on the Devices card, in every state of its checks', () => {
    const now = new Date()
    const pass = (id: ServerCheck['id']): ServerCheck => ({ id, status: 'pass', found: '' })
    const others = (Object.keys(SERVER_CHECKS) as ServerCheck['id'][]).filter((id) => SERVER_CHECKS[id].card !== 'devices').map(pass)
    // [devices, device-sign-ins, people not receiving]: what the devices check warns for, and fails for.
    const states: [ServerCheck['status'], ServerCheck['status'], number][] = [
      ['pass', 'pass', 0],
      ['warn', 'pass', 1], // a person not receiving: the walk-through's state
      ['warn', 'pass', 3],
      ['warn', 'pass', 0], // a device failing, an error in Skirl's code, a test asked for
      ['pass', 'warn', 0], // a device to open Skirl once
      ['warn', 'warn', 2],
      ['fail', 'fail', 0], // the device list could not be read
    ]
    for (const [dev, signIns, people] of states) {
      const checks = [...others, { ...pass('devices'), status: dev }, { ...pass('device-sign-ins'), status: signIns }]
      const v = serverVerdict({ last: { at: at(), checks }, running: false }, people, now)
      const card = cardsOf(null, v.checks, false, here).find((c) => c.id === 'devices')
      expect(statusLook(v.status), `devices ${dev}, sign-ins ${signIns}, ${people} not receiving`).toEqual(statusLook(card?.status ?? 'running'))
      expect(v.kind).toBe(statusLook(v.status).icon)
    }
    // No current run: the card waits (no icon), Overview's line says so, unmarked.
    const waiting = serverVerdict({ last: null, running: true }, 1, now)
    expect(statusLook(cardsOf(null, waiting.checks, true, here).find((c) => c.id === 'devices')?.status ?? 'running')).toBeNull()
    expect(statusLook(waiting.status)).toEqual({ icon: 'warning', problem: true })
    expect(statusLook(serverVerdict({ last: null, running: true }, 0, now).status)).toEqual({ icon: 'warning', problem: false })
  })
})

describe('the cards', () => {
  it('say what the devices and deliveries checks found', () => {
    const checks: ServerCheck[] = [
      { id: 'devices', status: 'warn', found: '', counts: { receiving: 2, waiting: 0, failing: 1, people: 1, not_receiving: 0 } },
      { id: 'deliveries', status: 'pass', found: '', counts: { sent: 3, received: 5, failed: 0 } },
    ]
    const cards = Object.fromEntries(cardsOf(null, checks, false, here).map((c) => [c.id, c]))
    expect([cards.devices.title, cards.devices.sub]).toEqual(['1 device not receiving', '2 receiving, 0 waiting, 1 failing'])
    expect([cards.deliveries.title, cards.deliveries.sub]).toEqual(['Getting through', '8 sent, 5 received in the last 24 hours'])
  })

  // docs/specs/T4.md, item 5: what the Deliveries card says in each case.
  it('say what the deliveries check found, a quiet server included', () => {
    const card = (status: ServerCheck['status'], counts: Record<string, number>) => {
      const c = cardsOf(null, [{ id: 'deliveries', status, found: '', counts }], false, here).find((x) => x.id === 'deliveries')
      return [c?.status, c?.title, c?.sub]
    }
    const none = { queued: 0, sent: 0, received: 0, skipped: 0, failed: 0, messages: 0 }
    expect(card('pass', none)).toEqual(['pass', 'Nothing to send', 'Nothing published in the last 24 hours'])
    expect(card('pass', { ...none, messages: 3 })).toEqual(['pass', 'None due', '3 messages in the last 24 hours, no device subscribed'])
    expect(card('pass', { ...none, messages: 2, skipped: 2 })).toEqual(['pass', 'None sent', '2 skipped in the last 24 hours, none failed'])
    // A test notification alone is a notification sent.
    expect(card('pass', { ...none, received: 1 })).toEqual(['pass', 'Getting through', '1 sent, 1 received in the last 24 hours'])
    // Recent deliveries lists messages only: the card says how many were tests (RC1).
    expect(card('pass', { ...none, received: 1, tests: 1 })).toEqual(['pass', 'Getting through', '1 sent, 1 received in the last 24 hours, 1 of them a test'])
    expect(card('pass', { ...none, messages: 5, received: 7, tests: 2 })[2]).toBe('7 sent, 7 received in the last 24 hours, 2 of them tests')
    expect(card('pass', { ...none, messages: 4, queued: 1, sent: 1, received: 2 })).toEqual(['pass', 'Getting through', '4 sent, 2 received in the last 24 hours'])
    expect(card('warn', { ...none, messages: 9, received: 9, failed: 1 })).toEqual(['warn', 'Notifications failing', '1 of 10 failed in the last 24 hours'])
    expect(card('fail', {})).toEqual(['fail', 'Not checked', 'The delivery log could not be read'])
    const running = cardsOf(null, null, true, here).find((x) => x.id === 'deliveries')
    expect([running?.title, running?.sub]).toEqual(['Checking…', ''])
  })

  it('name the connection checks that need attention', () => {
    const conn = {
      results: [
        { id: 'https', status: 'pass', found: '' },
        { id: 'scheme', status: 'fail', found: '' },
        { id: 'websocket', status: 'fail', found: '' },
      ],
      proxy: 'cloudflare',
      probe: null,
      clock: { id: 'clock', status: 'pass', found: '' },
    } as unknown as Connection
    const cards = cardsOf(conn, null, true, here)
    expect(connectionText(conn, cards)).toBe('2 connection checks from this browser need attention: HTTPS, Live connection.')
    expect(connectionText(null, cards)).toBe('Checking the connection from this browser…')
  })
})
