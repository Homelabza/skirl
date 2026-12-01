// SPDX-License-Identifier: AGPL-3.0-only

import { type Replacing, replacingText } from '../topic/captureTemplate.ts'

/**
 * Before saving over a template there already: what it replaces, with
 * Replace and Cancel (docs/specs/T3.md, D11; Cancel, the app's one way
 * back). A name a template cannot have says why, with nothing to press.
 */
export function ReplaceAsk({ ask, pending, onReplace, onKeep }: { ask: Replacing; pending: boolean; onReplace: () => void; onKeep: () => void }) {
  return (
    <div className="replace-ask" role="group" aria-label={ask.kind === 'alias' ? 'Name not allowed' : `Replace ${ask.name}?`}>
      <p className={ask.kind === 'alias' ? 'form-error' : undefined} role="alert">
        {replacingText(ask)}
      </p>
      {ask.kind !== 'alias' && (
        <div className="replace-ask-bar">
          <button type="button" className="btn btn-danger" disabled={pending} onClick={onReplace}>
            Replace {ask.name}
          </button>
          <button type="button" className="btn btn-outline" onClick={onKeep}>
            Cancel
          </button>
        </div>
      )}
    </div>
  )
}
