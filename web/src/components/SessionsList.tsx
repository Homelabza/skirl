// SPDX-License-Identifier: AGPL-3.0-only

import type { SessionRow } from '../api/types.ts'
import { ago } from '../lib/ago.ts'
import { useNow } from '../lib/useNow.ts'
import { platformOf } from '../push/state.ts'
import { KIND_RULE, KIND_TEXT } from '../session/labels.ts'

const day = new Intl.DateTimeFormat(undefined, { day: 'numeric', month: 'short', year: 'numeric' })

/** "Chrome on macOS", from a user agent; the raw text when nothing is known. */
function browserOf(ua: string): string {
  if (!ua) return 'Unknown browser'
  const p = platformOf(ua, 0)
  const browser = /Edg\//.test(ua) ? 'Edge' : /Firefox\//.test(ua) ? 'Firefox' : /Chrome\//.test(ua) ? 'Chrome' : /Safari\//.test(ua) ? 'Safari' : ''
  return browser && p.os ? `${browser} on ${p.os}` : ua.slice(0, 80)
}

/**
 * Someone's sessions (docs/specs/SEC2.md): where each was made, when it
 * was made and last used, when it ends, the devices it set up, and a way
 * to end it (which stops notifications to those devices at once).
 */
export function SessionsList({ sessions, onEnd, ending, self }: { sessions: SessionRow[]; onEnd: (id: string) => void; ending: boolean; self: boolean }) {
  const now = useNow(60_000)
  if (sessions.length === 0) return <p className="muted small">No session: {self ? 'you are' : 'they are'} signed in nowhere.</p>
  return (
    <ul className="sessions-list" aria-label="Sessions">
      {sessions.map((s) => (
        <li key={s.id}>
          <div className="session-text">
            <span>
              <strong>{KIND_TEXT[s.kind]}</strong> · {browserOf(s.user_agent)}
              {s.current && <span className="muted"> · this browser</span>}
              {s.locked && <span className="muted"> · locked</span>}
            </span>
            <span className="muted small">
              Signed in {ago(s.created_at, now)}, last used {ago(s.last_active_at, now)}
              {s.ip ? ` from ${s.ip}` : ''}. {s.ends_at ? `Ends ${day.format(new Date(s.ends_at * 1000))}.` : 'Does not end by itself.'}
            </span>
            <span className="muted small">{KIND_RULE[s.kind]}</span>
            {s.devices.length > 0 && <span className="muted small">Notifications to: {s.devices.join(', ')}</span>}
          </div>
          <button type="button" className="btn btn-outline btn-small" disabled={ending} onClick={() => onEnd(s.id)}>
            {s.current && self ? 'Sign out here' : 'End'}
          </button>
        </li>
      ))}
    </ul>
  )
}
