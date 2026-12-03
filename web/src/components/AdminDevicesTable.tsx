// SPDX-License-Identifier: AGPL-3.0-only

import { lazy, Suspense, useState } from 'react'
import { useAdminDevices, useAdminTestDevice } from '../api/setup.ts'
import type { AdminDeviceRow, AdminDevices, DeviceRowState } from '../api/types.ts'
import { ago } from '../lib/ago.ts'
import { errorText } from '../lib/errors.ts'
import { useNow } from '../lib/useNow.ts'
import { deviceName, deviceStatus } from '../push/deviceStatus.ts'
import { lastErrorText } from '../push/handler.ts'
import type { TestFact } from '../push/selfTest.ts'
import { CopyButton } from './CopyButton.tsx'
import { History } from './DevicesList.tsx'
import { QueryError } from './QueryError.tsx'
import { StatusIcon } from './StatusIcon.tsx'

// Loaded when an admin sends a test, not with the page.
const TestResult = lazy(() => import('./TestResult.tsx').then((m) => ({ default: m.TestResult })))

const STATES: Record<DeviceRowState, { label: string; icon: 'ok' | 'warning' | 'failed' }> = {
  receiving: { label: 'Receiving', icon: 'ok' },
  waiting: { label: 'Waiting for browser', icon: 'warning' },
  failing: { label: 'Not receiving', icon: 'failed' },
  not_installed: { label: 'Not installed', icon: 'failed' },
  blocked: { label: 'Blocked', icon: 'failed' },
  off: { label: 'Off', icon: 'warning' },
  unsupported: { label: 'Not supported', icon: 'warning' },
  insecure: { label: 'Needs HTTPS', icon: 'warning' },
  never: { label: 'No sign-in yet', icon: 'warning' },
}

const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`

/**
 * The line beside the list's heading. A device is a browser or phone with
 * notifications on (internal/diagnostics.SummariseAt counts them). A line
 * with a browser's last report (a seen_at, no device) is not one, so it is
 * counted apart: the P1 screenshot said "0 devices, 2 people" above two
 * rows of "Chrome on macOS", Blocked.
 */
function countLine(d: AdminDevices): string {
  const browsers = d.rows.filter((r) => !r.device_id && r.seen_at).length
  const line = `${plural(d.devices, 'device', 'devices')}, ${plural(d.people, 'person', 'people')}`
  return browsers ? `${line}, ${plural(browsers, 'browser', 'browsers')} without notifications` : line
}

/** Everyone's devices, and why each person who is not receiving is not. */
export function AdminDevicesTable({ installLink }: { installLink: string }) {
  const devices = useAdminDevices()
  const now = useNow()
  if (!devices.data) return <p className="muted">{devices.isError ? errorText(devices.error) : 'Loading…'}</p>
  const d = devices.data
  return (
    <section className="diag-section" aria-labelledby="devices-h">
      <div className="diag-bar">
        <h2 className="section-title" id="devices-h">
          Devices
        </h2>
        <span className="muted small">{countLine(d)}</span>
      </div>
      <QueryError query={devices} />
      <div className="table-wrap">
        <table className="diag-table data-table">
          <thead>
            <tr>
              <th scope="col">Person</th>
              <th scope="col">Device</th>
              <th scope="col">Skirl build</th>
              <th scope="col">Last delivered</th>
              <th scope="col">Status</th>
              <th scope="col">
                <span className="visually-hidden">Action</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {d.rows.map((r) => (
              <DeviceRow key={`${r.user_id}-${r.device_id ?? r.label}`} r={r} now={now} installLink={installLink} />
            ))}
          </tbody>
        </table>
      </div>
    </section>
  )
}

/** A line of the list: exported for its test. */
export function DeviceRow({ r, now, installLink }: { r: AdminDeviceRow; now: Date; installLink: string }) {
  const test = useAdminTestDevice()
  const [at, setAt] = useState(0)
  // A device says what is known and how old it is, and asks for a test
  // only for a reason (SEC3 A2); a browser's report keeps its state's words.
  const status = r.device_id ? deviceStatus(r, now) : null
  const st = status ?? STATES[r.state]
  // The test's result stays once it is back, though the device then turns receiving.
  const fact: TestFact | undefined = test.isPending
    ? { state: 'sending', at }
    : test.isError
      ? { state: 'error', at, text: errorText(test.error) }
      : test.data
        ? { state: 'sent', at, delivery: test.data }
        : undefined
  return (
    <tr className={st.icon === 'failed' ? 'is-failed' : undefined}>
      <td className="strong" data-label="Person">
        {r.user}
      </td>
      {/* A device's own name, or "Unnamed device" as the delivery log and Settings → Devices say; a person without one, what their browser reported. */}
      <td data-label="Device">{r.device_id ? deviceName(r.label) : r.label}</td>
      <td data-label="Skirl build">
        {r.device_id ? <span className="mono small">{r.worker_build || 'not reported yet'}</span> : null}
        {r.needs_update && <span className="small cell-sub status-text-warning">Needs to open Skirl once to update</span>}
        {r.untied && <span className="small cell-sub status-text-warning">Needs Skirl opened once</span>}
        {r.moving && <span className="small cell-sub muted">Moves to the new push key with its next notification</span>}
      </td>
      <td className="mono small" data-label="Last delivered">
        {r.last_received_at ? ago(r.last_received_at, now) : 'never'}
      </td>
      <td data-label="Status">
        <span className="device-status">
          <StatusIcon kind={st.icon} />
          <span className="device-status-text">
            <span className={`device-status-label status-text-${st.icon}`}>{st.label}</span>
            {r.reason && r.reason !== `${st.label}.` && <span className="muted small">{r.reason}</span>}
            {status?.reason && <span className="small status-text-warning">{status.reason}</span>}
            {r.state === 'receiving' && (r.waiting ?? 0) > 0 && (
              <span className="muted small">
                {r.waiting === 1 ? '1 notification not confirmed yet' : `${r.waiting} notifications not confirmed yet`}: they arrive when the device is
                back.
              </span>
            )}
            {r.last_error && (
              <span className="small device-last-error">
                Last error, {ago(r.last_error.at, now)}: {lastErrorText(r.last_error)}
              </span>
            )}
            {r.history && r.history.length > 0 && <History events={r.history} now={now} />}
          </span>
        </span>
      </td>
      <td className="diag-action">
        {r.device_id ? (
          (status?.test || fact) && (
            <>
              <button
                type="button"
                className="btn btn-outline btn-small"
                disabled={test.isPending}
                onClick={() => {
                  if (!r.device_id) return
                  setAt(Date.now())
                  test.mutate(r.device_id)
                }}
              >
                {test.isPending ? 'Sending…' : 'Send a test'}
              </button>
              {fact && (
                <Suspense fallback={null}>
                  <TestResult key={at} fact={fact} />
                </Suspense>
              )}
            </>
          )
        ) : (
          r.state !== 'unsupported' && <CopyButton text={installLink} label="Copy install link" />
        )}
      </td>
    </tr>
  )
}
