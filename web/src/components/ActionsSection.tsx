// SPDX-License-Identifier: AGPL-3.0-only

import { useEffect, useState } from 'react'
import { type Allowance, allowancesOf, forgetAllowance } from '../lib/allowedActions.ts'

// Settings → Action buttons (SEC2, XSS2): the addresses this person's
// message buttons may call from this device without asking, by topic, each
// with Remove. They are kept in this browser only (lib/allowedActions.ts),
// not on the server, so this reads them itself. Its own chunk, and it
// shares nothing with the first load's (e2e/firstload.spec.ts).

const day = new Intl.DateTimeFormat(undefined, { day: 'numeric', month: 'short', year: 'numeric' })

export default function ActionsSection({ user }: { user: number }) {
  const [list, setList] = useState<Allowance[] | null>(null)
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    let live = true
    void allowancesOf(user).then(
      (l) => live && setList(l),
      () => live && setList([]),
    )
    return () => {
      live = false
    }
  }, [user])
  const remove = async (a: Allowance) => {
    setBusy(true)
    try {
      await forgetAllowance(a)
      setList(await allowancesOf(user))
    } finally {
      setBusy(false)
    }
  }
  return (
    <section className="settings-section" aria-labelledby="actions-h">
      <h2 className="visually-hidden" id="actions-h">
        Action buttons
      </h2>
      <p className="muted">
        A message's button can send a request to an address its sender chose, which can be a device on your own network. Skirl asks before each one, unless you chose
        &ldquo;Always allow&rdquo; for its topic and address. These are allowed in this browser; everywhere else, and for anyone else signed in here, Skirl still asks.
      </p>
      {list && list.length > 0 ? (
        <ul className="device-list" aria-label="Allowed without asking">
          {list.map((a) => (
            <li key={`${a.topic}|${a.origin}`} className="device-item">
              <div className="device-main">
                <span className="device-label mono">{a.origin}</span>
                <span className="device-meta">
                  Buttons in <span className="mono">{a.topic}</span> · allowed {day.format(new Date(a.at * 1000))}
                </span>
              </div>
              <button type="button" className="btn btn-outline btn-small" disabled={busy} onClick={() => void remove(a)} aria-label={`Remove ${a.origin} for ${a.topic}`}>
                Remove
              </button>
            </li>
          ))}
        </ul>
      ) : (
        <p className="muted">{list ? 'None: every button asks before it sends.' : 'Loading…'}</p>
      )}
    </section>
  )
}
