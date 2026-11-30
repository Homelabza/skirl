// SPDX-License-Identifier: AGPL-3.0-only

import { useEffect, useState } from 'react'
import { Link } from 'react-router'
import { useRunDiagnostics } from '../api/setup.ts'
import type { ServerCheck } from '../api/types.ts'
import { CheckLine } from '../components/CheckLine.tsx'
import { errorText } from '../lib/errors.ts'
import { checkClock, type Result } from './checks.ts'
import { type Connection, runProbe } from './run.ts'
import { SERVER_TITLES, serverTitleOf, TITLES } from './titles.ts'

export function ServerCheckLine({ c }: { c: ServerCheck }) {
  return (
    <CheckLine check={c.id} status={c.status} title={serverTitleOf(c)} found={c.found} means={c.means}>
      {c.services && c.services.length > 0 && (
        <ul className="check-services">
          {c.services.map((s) => (
            <li key={s.host}>
              {s.name}: {s.not_checked ? 'not tried, as no device uses it' : s.ok ? 'answers' : s.problem}
            </li>
          ))}
        </ul>
      )}
      {c.fix && c.status !== 'pass' && <p className="fix-note">{c.fix}</p>}
      {c.link && c.status !== 'pass' && (
        <p>
          <Link to={c.link.to}>{c.link.label}</Link>
        </p>
      )}
    </CheckLine>
  )
}

/** Step 4: push keys, push services and the clock. Nothing to paste. */
export function StepPush({ conn, onNext }: { conn: Connection | null; onNext: () => void }) {
  const run = useRunDiagnostics()
  const [clock, setClock] = useState<Result | null>(conn?.clock ?? null)
  const { mutate } = run
  useEffect(() => {
    mutate()
  }, [mutate])
  useEffect(() => {
    if (clock) return
    void runProbe()
      .then((p) => setClock(checkClock(p.probe.server_time * 1000, (p.sentAt + p.gotAt) / 2)))
      .catch(() => setClock({ id: 'clock', status: 'fail', found: 'The server did not answer the test request.' }))
  }, [clock])
  const checks = run.data?.last?.checks.filter((c) => c.id === 'push-keys' || c.id === 'push-reach') ?? []
  const httpsWarned = conn?.results.some((r) => r.id === 'https' && r.status !== 'pass')
  return (
    <section className="panel auth-panel" aria-labelledby="push-h">
      <div className="panel-head">
        <h2 className="panel-title" id="push-h">
          Push keys
        </h2>
      </div>
      <div className="checks">
        {httpsWarned && (
          <p className="warning check-note" role="note">
            Notifications need HTTPS, and this page is on plain HTTP. Skirl works without it on your network; phones and desktops get notifications once it is
            reached over HTTPS. You can continue.
          </p>
        )}
        {run.isPending && <CheckLine status="running" title={SERVER_TITLES['push-keys'][0]} found="Checking…" />}
        {run.isError && <CheckLine status="fail" title="The checks did not run" found={errorText(run.error)} />}
        {checks.map((c) => (
          <ServerCheckLine key={c.id} c={c} />
        ))}
        {clock ? (
          <CheckLine check="clock" status={clock.status} title={TITLES.clock[clock.status === 'pass' ? 0 : 1]} found={clock.found} means={clock.means} />
        ) : (
          <CheckLine status="running" title={TITLES.clock[0]} found="Checking…" />
        )}
        <div className="fix-actions">
          <button type="button" className="btn btn-primary btn-large" onClick={onNext}>
            Continue
          </button>
          <button type="button" className="btn btn-outline btn-large" disabled={run.isPending} onClick={() => run.mutate()}>
            Check again
          </button>
        </div>
      </div>
    </section>
  )
}
