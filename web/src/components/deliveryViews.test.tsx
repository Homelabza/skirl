// SPDX-License-Identifier: AGPL-3.0-only

import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { MemoryRouter } from 'react-router'
import { describe, expect, it } from 'vitest'
import { DeliveryLog, LogLine } from '../admin/DeliveryLog.tsx'
import F from '../api/fixtures/contract4.json'
import { manageKeys } from '../api/manage.ts'
import { pushKeys } from '../api/push.ts'
import { adminKeys } from '../api/setup.ts'
import type { AdminDeviceRow, AdminDevices, Delivery, LogRow, ServerCheck } from '../api/types.ts'
import { cardsOf } from '../setup/diagnosticsCards.ts'
import { AdminDevicesTable, DeviceRow } from './AdminDevicesTable.tsx'
import { DeliveryLines } from './DeliveryLines.tsx'

// docs/specs/T5.md, section 2: what the delivery lines, the delivery log
// and Diagnostics → Devices show of the T5 fields (contract 4), rendered
// from the server's JSON (api/fixtures/contract4.json).

const NOW = new Date((F.device.last_error.at + 3 * 3600) * 1000)

function html(node: ReactNode, seed?: (qc: QueryClient) => void): string {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } })
  seed?.(qc)
  return renderToStaticMarkup(
    <QueryClientProvider client={qc}>
      <MemoryRouter>{node}</MemoryRouter>
    </QueryClientProvider>,
  )
}
const text = (h: string) => h.replace(/<[^>]+>/g, '').replace(/&#x27;/g, "'").replace(/&quot;/g, '"').replace(/&amp;/g, '&')

describe("a message's deliveries", () => {
  it("say in plain words that Skirl's code on the device failed, and where", () => {
    const h = html(<DeliveryLines messageId="aB3dE5fG7hJ9" now={NOW} />, (qc) =>
      qc.setQueryData(pushKeys.deliveries('aB3dE5fG7hJ9'), [F.deliveryHandlerFailed, F.deliveryShowFailed, { ...F.deliveryReceived, id: 43 }] as Delivery[]),
    )
    const t = text(h)
    expect(t).toContain("Shown by the phone, but Skirl's code on the device failed at setting the app badge: TypeError (setAppBadge is not a function)")
    expect(t).toContain("Arrived, but Skirl's code on the device could not show it: TypeError (Failed to execute 'showNotification')")
    expect(h).toContain('href="/help/delivery#shown-but-skirls-code-on-the-device-failed"')
    // Received with a failure is not the plain tick; received without one is.
    expect(h.match(/status-warning/g)?.length).toBe(2)
    expect(h.match(/status-ok/g)?.length).toBe(1)
  })
})

describe('the delivery log', () => {
  it("reads Status and the device from its address and shows them selected (Diagnostics' failed deliveries)", () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const h = renderToStaticMarkup(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={['/admin/log?status=failed&device=2']}>
          <DeliveryLog />
        </MemoryRouter>
      </QueryClientProvider>,
    )
    expect(h).toContain('<option value="failed" selected="">Failed</option>')
    expect(h.match(/selected=""/g)?.length).toBe(1)
    // Before the log has come: neither its id nor a name yet.
    expect(h).toContain('aria-pressed="true">One device only ✕</button>')
    expect(text(h)).toContain('Clear')
  })

  // The RC1 last pass, item 10: the device filter names the device as its
  // rows and Diagnostics → Devices do ("Device 1 only" before), and says so
  // when the device has been removed since, its lines with it.
  describe('names the device it is filtered to', () => {
    const log = (rows: LogRow[], devices?: AdminDeviceRow[]) => {
      const qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } })
      qc.setQueryData(manageKeys.log({ status: 'failed', user: '', topic: '', device: '2' }), { pages: [{ rows, next: '' }], pageParams: [''] })
      if (devices) qc.setQueryData(adminKeys.devices, { ...F.adminDevices, rows: devices })
      return renderToStaticMarkup(
        <QueryClientProvider client={qc}>
          <MemoryRouter initialEntries={['/admin/log?status=failed&device=2']}>
            <DeliveryLog />
          </MemoryRouter>
        </QueryClientProvider>,
      )
    }
    const chip = (h: string) => text(/aria-pressed="true">([^<]*) only ✕<\/button>/.exec(h)?.[1] ?? '')

    // And whose, as the rows name the person (the polish list before
    // 1.0.0: two people's "Chrome on macOS" read alike).
    it('by the name in its rows, and whose', () => {
      expect(chip(log([{ ...(F.logRow as LogRow), status: 'failed' }]))).toBe("owner's Skirl app on iPhone")
    })
    it('from everyone’s devices when no row matches', () => {
      const h = log([], F.adminDevices.rows as AdminDeviceRow[])
      expect(chip(h)).toBe("owner's Skirl app on iPhone")
      expect(text(h)).toContain('Nothing matches these filters.')
    })
    it("as two people's devices of one name read apart", () => {
      const sams = (F.adminDevices.rows as AdminDeviceRow[]).map((r) => (r.device_id === 2 ? { ...r, user: 'sam', label: 'Chrome on macOS' } : r))
      expect(chip(log([], sams))).toBe("sam's Chrome on macOS")
      expect(chip(log([{ ...(F.logRow as LogRow), user: 'sam', device: 'Chrome on macOS' }]))).toBe("sam's Chrome on macOS")
    })
    it('as removed when it is no longer there', () => {
      const h = log([], (F.adminDevices.rows as AdminDeviceRow[]).filter((r) => r.device_id !== 2))
      expect(chip(h)).toBe('A removed device')
      expect(text(h)).toContain('That device was removed, and its lines with it.')
      expect(h).not.toMatch(/Device 2\b/)
    })
    it('never by its id, though it has no name', () => {
      expect(chip(log([{ ...(F.logRow as LogRow), device: '' }]))).toBe("owner's unnamed device")
    })
  })

  // The RC1 last pass, item 11: a test notification belongs to no topic,
  // and its Topic says so, in the table and on a phone's card alike (the
  // same cell, its data-label shown beside it below 720 px).
  it('says "Test notification" for a test row’s topic, never leaves it empty', () => {
    const test: LogRow = { ...(F.logRow as LogRow), test: true, message_id: '', message_title: '', message_text: '', topic: '', handler: undefined }
    const h = html(
      <table>
        <tbody>
          <LogLine r={test} now={NOW} onDevice={() => undefined} />
        </tbody>
      </table>,
    )
    const cell = /<td data-label="Topic"[^>]*>(.*?)<\/td>/.exec(h)?.[1] ?? ''
    expect(text(cell)).toBe('Test notification')
    expect(text(/<td data-label="Message"[^>]*>(.*?)<\/td>/.exec(h)?.[1] ?? '')).toBe('Test notification')
    // A message's row keeps its topic, in the code font.
    const message = html(
      <table>
        <tbody>
          <LogLine r={F.logRow as LogRow} now={NOW} onDevice={() => undefined} />
        </tbody>
      </table>,
    )
    expect(message).toMatch(/<td data-label="Topic" class="mono">alerts<\/td>/)
  })

  it("shows a failing step of Skirl's code under the status", () => {
    const h = html(
      <table>
        <tbody>
          <LogLine r={F.logRow as LogRow} now={NOW} onDevice={() => undefined} />
        </tbody>
      </table>,
    )
    expect(text(h)).toContain('Shown without its buttons: ReferenceError (Notification is not defined)')
    expect(h).toContain('status-text-warning')
  })
})

// T6: what the push service said when it refused a push, on a message's
// deliveries and in the log: in quotes, as plain text, never as markup.
describe("the push service's answer", () => {
  const said = 'invalid urgency header defined. Valid options are: high, normal and low.'
  const hostile = '<img src=x onerror=alert(1)> refused'
  it("is shown under a failed delivery of a message, in the push service's words", () => {
    const failed = { ...F.deliveryReceived, id: 44, status: 'failed', reason: 'push service refused: 400', answer: said, handler: undefined } as Delivery
    const t = text(html(<DeliveryLines messageId="aB3dE5fG7hJ9" now={NOW} />, (qc) => qc.setQueryData(pushKeys.deliveries('aB3dE5fG7hJ9'), [failed])))
    expect(t).toContain(`failed: push service refused: 400`)
    expect(t).toContain(`The push service said: “${said}”`)
  })
  it('is shown in the log, as text', () => {
    const h = html(
      <table>
        <tbody>
          <LogLine r={{ ...(F.logRow as LogRow), status: 'failed', reason: 'push service refused: 400', answer: hostile, handler: undefined }} now={NOW} onDevice={() => undefined} />
        </tbody>
      </table>,
    )
    expect(h).not.toContain('<img')
    expect(text(h)).toContain('The push service said: “<img src=x onerror=alert(1)> refused”'.replace(/</g, '&lt;').replace(/>/g, '&gt;'))
  })
  it('is not shown when the push service said nothing', () => {
    const h = html(<DeliveryLines messageId="aB3dE5fG7hJ9" now={NOW} />, (qc) => qc.setQueryData(pushKeys.deliveries('aB3dE5fG7hJ9'), [{ ...F.deliveryReceived, id: 45 }] as Delivery[]))
    expect(text(h)).not.toContain('The push service said')
  })
  it('link into Help by "Learn more" after the status, never by the status itself (the RC1 review, item 10)', () => {
    const h = html(<DeliveryLines messageId="aB3dE5fG7hJ9" now={NOW} />, (qc) =>
      qc.setQueryData(pushKeys.deliveries('aB3dE5fG7hJ9'), [F.deliveryHandlerFailed, F.deliveryShowFailed, { ...F.deliveryReceived, id: 46 }] as Delivery[]),
    )
    const links = [...h.matchAll(/<a [^>]*href="([^"]*)"[^>]*>(.*?)<\/a>/g)].map((m) => ({ to: m[1], text: text(m[2]) }))
    expect(links.filter((l) => l.to.startsWith('/help/')).length).toBeGreaterThanOrEqual(3)
    for (const l of links) if (l.to.startsWith('/help/')) expect(l, `a link to ${l.to}`).toEqual({ to: l.to, text: 'Learn more' })
    // The received line's status is plain text, its entry after it.
    expect(text(h)).toMatch(/[Rr]eceived[^<]*Learn more/)
  })
})

describe('Diagnostics → Devices', () => {
  const rows = F.adminDevices.rows as AdminDeviceRow[]
  const row = (r: AdminDeviceRow) =>
    html(
      <table>
        <tbody>
          <DeviceRow r={r} now={NOW} installLink="https://notify.example.com/install" />
        </tbody>
      </table>,
    )

  it('shows the build, "Needs to open Skirl once to update" and the last error with its time', () => {
    const t = text(row(rows[0]))
    expect(t).toContain('mhw7c3p0')
    expect(t).toContain('Needs to open Skirl once to update')
    expect(t).toContain(
      "Last error, 3 h ago: Skirl's code on the device could not show a notification: TypeError (Call to showNotification() while handling a `push` event did not include NotificationOptions that specify a valid defaultAction url)",
    )
  })

  // The polish list before 1.0.0: an unnamed device's cell was blank.
  it('names an unnamed device as the delivery log and Settings → Devices do, a person without one by their browser', () => {
    const cell = (h: string) => text(/<td data-label="Device">(.*?)<\/td>/.exec(h)?.[1] ?? '')
    expect(cell(row({ ...rows[0], label: '' }))).toBe('Unnamed device')
    expect(cell(row(rows[0]))).toBe('Skirl app on iPhone')
    expect(cell(row({ user_id: 9, user: 'bob', label: 'No device yet', state: 'off', reason: 'Signed in, but notifications are not on in any browser yet.' } as AdminDeviceRow))).toBe('No device yet')
  })

  it('shows an up-to-date device without the mark, and one that never reported', () => {
    const up = text(row(rows[1]))
    expect(up).toContain('mhx2k9q1')
    expect(up).not.toContain('Needs to open Skirl')
    expect(up).not.toContain('Last error')
    expect(text(row(rows[2]))).toContain('not reported yet')
  })

  // RC4: the P1 screenshot said "0 devices, 2 people" above two rows of
  // "Chrome on macOS", Blocked. Those rows are what each person's browser
  // last reported, not devices (internal/diagnostics.SummariseAt), and the
  // line counts them apart.
  it('counts a browser that reported, which is not a device, apart from the devices', () => {
    const line = (d: AdminDevices) => {
      const h = html(<AdminDevicesTable installLink="https://notify.example.com/install" />, (qc) => qc.setQueryData(adminKeys.devices, d))
      return text(/<div class="diag-bar">.*?<span class="muted small">(.*?)<\/span>/.exec(h)?.[1] ?? '')
    }
    const blocked = (user_id: number, user: string): AdminDeviceRow => ({
      user_id, user, display_name: user, label: 'Chrome on macOS', state: 'blocked', reason: 'Notifications are blocked in that browser.', last_received_at: 0, seen_at: 1_795_600_000,
    })
    const none = { user_id: 9, user: 'bob', display_name: 'bob', label: 'No device yet', state: 'off', reason: 'Signed in, but notifications are not on in any browser yet.', last_received_at: 0 } as AdminDeviceRow
    expect(line({ rows: [blocked(1, 'layout'), blocked(2, 'one')], devices: 0, people: 2, not_receiving: 2, by_state: {} })).toBe('0 devices, 2 people, 2 browsers without notifications')
    expect(line({ ...(F.adminDevices as AdminDevices), rows: [...rows, blocked(8, 'kim')], people: 3 })).toBe('3 devices, 3 people, 1 browser without notifications')
    // A line saying someone has no device yet names no browser.
    expect(line({ ...(F.adminDevices as AdminDevices), rows: [...rows, none], people: 3 })).toBe('3 devices, 3 people')
    expect(line(F.adminDevices as AdminDevices)).toBe('3 devices, 2 people')
  })

  it('counts the devices to update on the Devices card', () => {
    const devices: ServerCheck = { id: 'devices', status: 'warn', found: '', counts: { receiving: 1, waiting: 2, failing: 0, not_receiving: 1 } }
    const card = cardsOf(null, [devices], false, { https: true, hostname: 'notify.example.com' }, rows).find((c) => c.id === 'devices')
    expect(card?.sub).toBe('1 receiving, 2 waiting, 0 failing, 1 needs to open Skirl once to update')
    const none = cardsOf(null, [devices], false, { https: true, hostname: 'notify.example.com' }, [rows[1]]).find((c) => c.id === 'devices')
    expect(none?.sub).toBe('1 receiving, 2 waiting, 0 failing')
  })

  it("names a failing handler in the Devices card's title when everyone is receiving", () => {
    const devices: ServerCheck = { id: 'devices', status: 'warn', found: '', counts: { receiving: 2, waiting: 0, failing: 0, not_receiving: 0, handler_errors: 1 } }
    const card = cardsOf(null, [devices], false, { https: true, hostname: 'notify.example.com' }, [rows[1]]).find((c) => c.id === 'devices')
    expect(card?.title).toBe("1 device where Skirl's code failed")
  })
})
