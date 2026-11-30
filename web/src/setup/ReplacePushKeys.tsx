// SPDX-License-Identifier: AGPL-3.0-only

import { useState } from 'react'
import { useRotatePushKey } from '../api/setup.ts'
import { errorText } from '../lib/errors.ts'

/**
 * "Replace the push keys" on Diagnostics' Push card (SEC3 DEV3): after a
 * copy of the database or of a backup got out, a new pair, which every
 * device moves to by itself with its next notification.
 */
export function ReplacePushKeys() {
  const rotate = useRotatePushKey()
  const [asking, setAsking] = useState(false)
  if (rotate.isSuccess) {
    const n = rotate.data.moving
    return (
      <p className="small diag-card-note" role="status">
        Replaced. {n === 0 ? 'No device has to move.' : `${n} ${n === 1 ? 'device moves' : 'devices move'} to the new keys with the next notification.`}
      </p>
    )
  }
  if (!asking) {
    return (
      <button type="button" className="btn btn-ghost btn-small diag-card-open" onClick={() => setAsking(true)}>
        Replace the push keys
      </button>
    )
  }
  return (
    <div className="diag-card-note">
      <p className="small">
        For when a copy of the database or a backup may have got out. Every device moves to the new keys with its next notification, or when Skirl is opened on
        it; notifications keep arriving meanwhile.
      </p>
      <div className="device-buttons">
        <button type="button" className="btn btn-primary btn-small" disabled={rotate.isPending} onClick={() => rotate.mutate()}>
          {rotate.isPending ? 'Replacing…' : 'Replace them'}
        </button>
        <button type="button" className="btn btn-ghost btn-small" onClick={() => setAsking(false)}>
          Cancel
        </button>
      </div>
      {rotate.isError && (
        <p className="small form-error" role="alert">
          {errorText(rotate.error)}
        </p>
      )}
    </div>
  )
}
