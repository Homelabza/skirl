// SPDX-License-Identifier: AGPL-3.0-only

import { useId, useState } from 'react'
import { useVersions } from '../api/queries.ts'
import type { Message } from '../api/types.ts'
import { formatTime } from '../lib/time.ts'
import { ErrorText } from './ErrorText.tsx'

/**
 * "Updated N times": the earlier versions of a message's sequence
 * (docs/specs/M6b.md, section 3), loaded when opened.
 */
export function Versions({ message: m, now }: { message: Message; now: Date }) {
  const [open, setOpen] = useState(false)
  const id = useId()
  const versions = useVersions(m, open)
  const n = m.updates ?? 0
  if (n === 0) return null
  const earlier = (versions.data?.messages ?? []).filter((v) => v.id !== m.id)
  return (
    <div className="versions">
      <button type="button" className="btn btn-ghost btn-small" aria-expanded={open} aria-controls={id} onClick={() => setOpen(!open)}>
        {n === 1 ? 'Updated once' : `Updated ${n} times`}
      </button>
      {open && (
        <div id={id}>
          {versions.isPending ? (
            <p className="muted small">Loading…</p>
          ) : versions.data === undefined ? (
            <p className="form-error"><ErrorText error={versions.error} /></p>
          ) : earlier.length === 0 ? (
            <p className="muted small">The earlier versions have expired.</p>
          ) : (
            <ol className="versions-list" aria-label="Earlier versions">
              {earlier.map((v) => (
                <li key={v.id} className="versions-item">
                  <span className="muted small">{formatTime(v.time, now).full}</span>
                  {v.title && <span className="versions-title">{v.title}</span>}
                  <span className="versions-body">{v.message}</span>
                </li>
              ))}
            </ol>
          )}
        </div>
      )}
    </div>
  )
}
