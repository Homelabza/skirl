// SPDX-License-Identifier: AGPL-3.0-only

import { useState } from 'react'
import { useDeleteDevice, useDevices, useRenameDevice, useTestDevice } from '../api/push.ts'
import type { Device, DeviceEvent } from '../api/types.ts'
import { ago } from '../lib/ago.ts'
import { errorText } from '../lib/errors.ts'
import { useNow } from '../lib/useNow.ts'
import { deviceName, deviceStatus, eventText } from '../push/deviceStatus.ts'
import { usePush } from '../push/usePush.ts'
import { StatusIcon } from './StatusIcon.tsx'
import { deviceHelp } from '../help/entries.ts'
import { HelpEntry } from './HelpEntry.tsx'

/** Every device that gets this user's notifications. */
export function DevicesList() {
  const devices = useDevices()
  const push = usePush()
  const now = useNow()
  if (!devices.data || devices.data.length === 0) {
    return <p className="muted">{devices.isPending ? 'Loading…' : 'No device receives your notifications yet.'}</p>
  }
  return (
    <ul className="device-list">
      {devices.data.map((d) => (
        <DeviceItem key={d.id} device={d} current={push.device?.id === d.id} now={now} onTurnOff={push.turnOff} />
      ))}
    </ul>
  )
}

type ItemProps = { device: Device; current: boolean; now: Date; onTurnOff: () => Promise<void> }

function DeviceItem({ device: d, current, now, onTurnOff }: ItemProps) {
  const rename = useRenameDevice()
  const remove = useDeleteDevice()
  const test = useTestDevice()
  const [editing, setEditing] = useState(false)
  const [label, setLabel] = useState(d.label)
  // What is known and how old it is; a test only for a reason (SEC3 A2).
  const st = deviceStatus(d, now)
  return (
    <li className="device-item">
      <div className="device-main">
        {editing ? (
          <form
            className="device-rename"
            onSubmit={(e) => {
              e.preventDefault()
              rename.mutate({ id: d.id, label }, { onSuccess: () => setEditing(false) })
            }}
          >
            <label className="visually-hidden" htmlFor={`dev-${d.id}`}>
              Name of this device
            </label>
            <input id={`dev-${d.id}`} className="input" value={label} maxLength={128} onChange={(e) => setLabel(e.target.value)} autoFocus />
            <button type="submit" className="btn btn-primary btn-small" disabled={rename.isPending || label === d.label}>
              Save
            </button>
            <button type="button" className="btn btn-ghost btn-small" onClick={() => (setLabel(d.label), setEditing(false))}>
              Cancel
            </button>
          </form>
        ) : (
          <span className="device-label">
            {deviceName(d.label)}
            {current && <span className="device-current">This device</span>}
          </span>
        )}
        <span className="device-meta">{[d.platform, d.installed ? 'installed app' : null].filter(Boolean).join(' · ')}</span>
        {d.needs_update && <span className="device-update status-text-warning">Needs to open Skirl once to update</span>}
        <span className={`device-state state-${d.state}`}>
          <StatusIcon kind={st.icon} />
          {st.label}
          {d.state_reason ? `: ${d.state_reason}` : ''}
          {d.state !== 'receiving' && (
            <>
              {' '}
              <HelpEntry to={deviceHelp(d.state)} />
            </>
          )}
        </span>
        {st.reason && <span className="device-attention status-text-warning">{st.reason}</span>}
        {test.isError && <span className="small status-text-failed">{errorText(test.error)}</span>}
        {test.isSuccess && <span className="small muted">Test sent: it confirms when it arrives.</span>}
        {d.history && d.history.length > 0 && <History events={d.history} now={now} />}
      </div>
      {!editing && (
        <div className="device-buttons">
          {st.test && (
            <button type="button" className="btn btn-outline btn-small" disabled={test.isPending} onClick={() => test.mutate(d.id)}>
              {test.isPending ? 'Sending…' : 'Send a test'}
            </button>
          )}
          <button type="button" className="btn btn-outline btn-small" onClick={() => setEditing(true)} aria-label={`Rename ${deviceName(d.label)}`}>
            Rename
          </button>
          <button
            type="button"
            className="btn btn-outline btn-small"
            disabled={remove.isPending}
            // This browser: unsubscribe it too, or it would register again.
            onClick={() => (current ? void onTurnOff() : remove.mutate(d.id))}
            aria-label={`Remove ${deviceName(d.label)}`}
          >
            Remove
          </button>
        </div>
      )}
    </li>
  )
}

/** A device's last confirmations, failures, changes and returns, opened on demand. */
export function History({ events, now }: { events: DeviceEvent[]; now: Date }) {
  return (
    <details className="device-history">
      <summary>History</summary>
      <ul>
        {events.map((e, i) => (
          <li key={`${e.at}-${e.kind}-${i}`}>
            <span className="mono small">{ago(e.at, now)}</span> {eventText(e)}
          </li>
        ))}
      </ul>
    </details>
  )
}
