// SPDX-License-Identifier: AGPL-3.0-only

import { useEffect, useState } from 'react'
import { applyUpdate, onUpdate } from '../push/worker.ts'

/** "New version — reload": the new worker takes over only when asked. */
export function UpdatePrompt() {
  const [ready, setReady] = useState(false)
  useEffect(() => onUpdate(() => setReady(true)), [])
  if (!ready) return null
  return (
    <div className="update-prompt" role="status">
      <span>New version of Skirl.</span>
      <button type="button" className="btn btn-primary btn-small" onClick={applyUpdate}>
        Reload
      </button>
    </div>
  )
}
