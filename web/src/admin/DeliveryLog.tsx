// SPDX-License-Identifier: AGPL-3.0-only

import { type FormEvent, useState } from 'react'
import { Link, useSearchParams } from 'react-router'
import { useDeliveryLog } from '../api/manage.ts'
import { useAdminDevices } from '../api/setup.ts'
import type { DeliveryStatus, LogFilter, LogRow } from '../api/types.ts'
import { AnswerLine, HandlerLine } from '../components/DeliveryLines.tsx'
import { closedNote, groupedLog } from '../components/deliveryGroups.ts'
import { HelpEntry } from '../components/HelpEntry.tsx'
import { StatusIcon } from '../components/StatusIcon.tsx'
import { statusHelp } from '../help/entries.ts'
import { deviceName, ownedDevice } from '../push/deviceStatus.ts'
import { failureWhere } from '../lib/failures.ts'
import { formatTime } from '../lib/time.ts'
import { useNow } from '../lib/useNow.ts'
import { AdminPage } from './AdminPage.tsx'
import { QueryError } from '../components/QueryError.tsx'

const STATUS: Record<DeliveryStatus, { label: string; icon: 'ok' | 'warning' | 'failed' }> = {
  received: { label: 'Received', icon: 'ok' },
  sent: { label: 'Sent', icon: 'ok' },
  queued: { label: 'Queued', icon: 'warning' },
  skipped: { label: 'Not sent', icon: 'warning' },
  failed: { label: 'Failed', icon: 'failed' },
}

const FILTERS = ['status', 'user', 'topic', 'device'] as const

/**
 * The device the log is filtered to, by name and whose (the RC1 last pass,
 * item 10; the polish list before 1.0.0: two people's "Chrome on macOS"
 * read alike): from its rows, which are all that device's, else from
 * everyone's devices (Diagnostics → Devices), asked only then. A device
 * removed since has no rows left, since its lines go with it: "removed"
 * once the list says it is not there; undefined while that is not known yet.
 */
function useFilteredDevice(id: string, rows: LogRow[], loaded: boolean): { name?: string; removed: boolean } {
  const row = id ? rows.find((r) => String(r.device_id) === id) : undefined
  const devices = useAdminDevices(!!id && loaded && !row)
  if (!id) return { removed: false }
  if (row) return { name: ownedDevice(row.user, row.device), removed: false }
  const known = devices.data?.rows.find((r) => r.device_id !== undefined && String(r.device_id) === id)
  if (known) return { name: ownedDevice(known.user, known.label), removed: false }
  return { removed: devices.isSuccess }
}

/** Admin → Delivery log: every push, newest first; the filters are in the URL. */
export function DeliveryLog() {
  const [params, setParams] = useSearchParams()
  // The filters from the address (router.tsx's handle.query for /admin/log):
  // Diagnostics links here with ?status=failed and a failing ?device=.
  const filter: LogFilter = {
    status: params.get('status') ?? '',
    user: params.get('user') ?? '',
    topic: params.get('topic') ?? '',
    device: params.get('device') ?? '',
  }
  const log = useDeliveryLog(filter)
  const now = useNow(60_000)
  const rows = log.data?.pages.flatMap((p) => p.rows) ?? []
  const set = (f: LogFilter) =>
    setParams(
      () => {
        const p = new URLSearchParams()
        for (const k of FILTERS) if (f[k]) p.set(k, f[k] ?? '')
        return p
      },
      { replace: true },
    )
  const filtered = FILTERS.some((k) => filter[k])
  const device = useFilteredDevice(filter.device ?? '', rows, log.isSuccess)
  return (
    <AdminPage title="Delivery log" sub="Each push to each device, newest first, test notifications included. A row opens its message.">
      <div className="diag-body">
        <LogFilters value={filter} onChange={set} device={device} />
        <QueryError query={log} />
        {log.isSuccess && rows.length === 0 && (
          <p className="empty">{device.removed ? 'That device was removed, and its lines with it.' : filtered ? 'Nothing matches these filters.' : 'No pushes yet.'}</p>
        )}
        {rows.length > 0 && (
          <div className="table-wrap">
            <table className="diag-table data-table">
              <thead>
                <tr>
                  <th scope="col">Time</th>
                  <th scope="col">Message</th>
                  <th scope="col">Topic</th>
                  <th scope="col">Person</th>
                  <th scope="col">Device</th>
                  <th scope="col">Status</th>
                </tr>
              </thead>
              <tbody>
                {rows.map((r) => (
                  <LogLine key={r.id} r={r} now={now} onDevice={() => set({ ...filter, device: String(r.device_id) })} />
                ))}
              </tbody>
            </table>
          </div>
        )}
        {log.hasNextPage && (
          <div>
            <button type="button" className="btn btn-outline" disabled={log.isFetchingNextPage} onClick={() => void log.fetchNextPage()}>
              {log.isFetchingNextPage ? 'Loading…' : 'Older'}
            </button>
          </div>
        )}
      </div>
    </AdminPage>
  )
}

/** The filters; what is typed applies on Filter, the rest at once. */
function LogFilters({ value, onChange, device }: { value: LogFilter; onChange: (f: LogFilter) => void; device: { name?: string; removed: boolean } }) {
  const [user, setUser] = useState(value.user ?? '')
  const [topic, setTopic] = useState(value.topic ?? '')
  const clear = () => {
    setUser('')
    setTopic('')
    onChange({})
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    onChange({ ...value, user: user.trim(), topic: topic.trim() })
  }
  return (
    <form className="log-filters" onSubmit={submit} aria-label="Filters">
      <label className="field">
        <span className="field-label">Status</span>
        <select className="input select" value={value.status ?? ''} onChange={(e) => onChange({ ...value, status: e.target.value })}>
          <option value="">Any</option>
          {(Object.keys(STATUS) as DeliveryStatus[]).map((s) => (
            <option key={s} value={s}>
              {STATUS[s].label}
            </option>
          ))}
        </select>
      </label>
      <label className="field">
        <span className="field-label">Person</span>
        <input className="input mono" value={user} onChange={(e) => setUser(e.target.value)} placeholder="user name" autoComplete="off" spellCheck={false} />
      </label>
      <label className="field">
        <span className="field-label">Topic</span>
        <input className="input mono" value={topic} onChange={(e) => setTopic(e.target.value)} placeholder="topic" autoComplete="off" spellCheck={false} />
      </label>
      <button type="submit" className="btn btn-outline">
        Filter
      </button>
      {value.device && (
        <button type="button" className="chip" aria-pressed="true" onClick={() => onChange({ ...value, device: '' })}>
          {device.name ?? (device.removed ? 'A removed device' : 'One device')} only ✕
        </button>
      )}
      {(value.status || value.user || value.topic || value.device) && (
        <button type="button" className="btn btn-outline" onClick={clear}>
          Clear
        </button>
      )}
    </form>
  )
}

/** A line of the log: exported for its test. */
export function LogLine({ r, now, onDevice }: { r: LogRow; now: Date; onDevice: () => void }) {
  // A repeat on a device already alerted: Grouped, or a quiet update (deliveryGroups.ts).
  const grouped = groupedLog(r)
  const st = grouped ?? STATUS[r.status]
  const closed = closedNote(r, now)
  // A step of Skirl's code on the device failed: never the plain tick.
  const icon = r.handler && st.icon === 'ok' ? 'warning' : st.icon
  const time = formatTime(r.created_at, now)
  return (
    <tr className={st.icon === 'failed' ? 'is-failed' : undefined}>
      <td data-label="Time" className="mono small">
        <time dateTime={time.iso} title={time.full}>
          {time.label}
        </time>
      </td>
      <td data-label="Message">
        {r.test ? (
          <span className="muted">Test notification</span>
        ) : (
          <Link to={`/m/${encodeURIComponent(r.message_id)}`} className="log-message">
            {r.message_title || r.message_text || r.message_id}
          </Link>
        )}
        {r.message_title && r.message_text && <span className="small muted cell-sub">{r.message_text}</span>}
      </td>
      {/* A test belongs to no topic: the card on a phone says so rather than leave it empty (the RC1 last pass, item 11). */}
      <td data-label="Topic" className={r.test ? undefined : 'mono'}>
        {r.test ? <span className="muted">Test notification</span> : r.topic}
      </td>
      <td data-label="Person" className="mono">
        {r.user}
      </td>
      <td data-label="Device">
        <button type="button" className="link-button" onClick={onDevice} title="Show only this device">
          {deviceName(r.device)}
        </button>
      </td>
      <td data-label="Status">
        <span className="device-status">
          <StatusIcon kind={icon} />
          <span className="device-status-text">
            <span className={`device-status-label status-text-${icon}`}>{st.label}</span>
            {r.reason && !grouped && <span className="muted small">{r.reason}</span>}
            {grouped && (
              <span className="muted small">
                {grouped.note} <HelpEntry to={statusHelp(r.status, 'grouped')} />
              </span>
            )}
            {closed && <span className="muted small">{closed}</span>}
            {r.status === 'failed' && (
              <span className="muted small">
                {failureWhere(r.reason)} <HelpEntry to={statusHelp(r.status, r.reason)} />
              </span>
            )}
            <AnswerLine d={r} className="muted small log-answer" />
            {r.attempts > 1 && <span className="muted small">{r.attempts} attempts</span>}
            <HandlerLine d={r} className="small log-handler" />
          </span>
        </span>
      </td>
    </tr>
  )
}
