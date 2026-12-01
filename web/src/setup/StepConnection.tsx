// SPDX-License-Identifier: AGPL-3.0-only

import { useCallback, useEffect, useState } from 'react'
import { useSkip } from '../api/setup.ts'
import type { SetupSettings } from '../api/types.ts'
import { CheckLine } from '../components/CheckLine.tsx'
import { FixBlock } from '../components/FixBlock.tsx'
import { CONNECTION_CHECKS } from './checks.ts'
import { fixFor, proxyFailures } from './fixes.ts'
import { PICKABLE, PROXY_NAMES, type ProxyKind } from './proxy.ts'
import { type Connection, runConnectionChecks } from './run.ts'
import { hostnameOf, pathOf, titleOf, TITLES } from './titles.ts'
import { TrustProxy } from './TrustProxy.tsx'

/**
 * The connection checks, each with its sentence; for the failures the fix
 * for the detected proxy (or the one picked), "Trust this proxy" where
 * that is the fix, "Check again" (as step 4 says it) and "Continue without
 * it".
 */
export function ConnectionChecks({
  settings,
  conn,
  setConn,
  onContinue,
  continueLabel = 'Continue',
}: {
  settings: SetupSettings
  conn: Connection | null
  setConn: (c: Connection) => void
  onContinue?: () => void
  continueLabel?: string
}) {
  const [running, setRunning] = useState(false)
  const [picked, setPicked] = useState<ProxyKind | null>(null)
  const skip = useSkip()
  const run = useCallback(async () => {
    setRunning(true)
    try {
      setConn(await runConnectionChecks(settings.base_url.value))
    } finally {
      setRunning(false)
    }
  }, [settings.base_url.value, setConn])
  // The first run starts on its own; later ones from "Check again".
  useEffect(() => {
    if (conn) return
    let live = true
    void runConnectionChecks(settings.base_url.value).then((c) => live && setConn(c))
    return () => {
      live = false
    }
  }, [conn, settings.base_url.value, setConn])

  if (!conn) {
    return (
      <div className="checks" aria-busy="true">
        {CONNECTION_CHECKS.map((id) => (
          <CheckLine key={id} status="running" title={TITLES[id][0]} found="Checking…" />
        ))}
      </div>
    )
  }
  const proxy = picked ?? conn.proxy
  const failed = proxyFailures(conn.results)
  const problems = conn.results.filter((r) => r.status !== 'pass')
  const fix = fixFor(proxy, failed, hostnameOf(settings.base_url.value))
  const trust = conn.results.some((r) => r.trust)
  const continueWithout = async () => {
    for (const r of problems) await skip.mutateAsync(r.id)
    onContinue?.()
  }
  return (
    <div className="checks">
      {conn.results.map((r) => (
        <CheckLine key={r.id} check={r.id} status={r.status} title={titleOf(r)} found={r.found} means={r.means} />
      ))}
      {problems.length > 0 && (
        <div className="fix-area">
          {trust && conn.probe && <TrustProxy probe={conn.probe.probe} settings={settings} onDone={() => void run()} />}
          {fix && <FixBlock fix={fix} hostname={hostnameOf(settings.base_url.value)} />}
          <div className="fix-actions">
            <button type="button" className="btn btn-primary btn-large" disabled={running} onClick={() => void run()}>
              {running ? 'Checking…' : 'Check again'}
            </button>
            {failed.length > 0 && (
              <label className="fix-picker">
                <span className="visually-hidden">Show for another proxy</span>
                <select className="input select" value={proxy} onChange={(e) => setPicked(e.target.value as ProxyKind)}>
                  {PICKABLE.map((k) => (
                    <option key={k} value={k}>
                      {k === conn.proxy ? `${PROXY_NAMES[k]} (detected)` : k === 'unknown' ? 'Another proxy' : `Show for ${PROXY_NAMES[k]}`}
                    </option>
                  ))}
                </select>
              </label>
            )}
            {onContinue && (
              <button type="button" className="btn btn-ghost btn-large" disabled={skip.isPending} onClick={() => void continueWithout()}>
                Continue without it
              </button>
            )}
          </div>
        </div>
      )}
      {problems.length === 0 && onContinue && (
        <div className="fix-actions">
          <button type="button" className="btn btn-primary btn-large" onClick={onContinue}>
            {continueLabel}
          </button>
          <button type="button" className="btn btn-outline btn-large" disabled={running} onClick={() => void run()}>
            {running ? 'Checking…' : 'Check again'}
          </button>
        </div>
      )}
    </div>
  )
}

/** Step 3. */
export function StepConnection({ settings, conn, setConn, onNext }: { settings: SetupSettings; conn: Connection | null; setConn: (c: Connection) => void; onNext: () => void }) {
  return (
    <section className="panel auth-panel" aria-labelledby="conn-h">
      <div className="panel-head">
        <h2 className="panel-title" id="conn-h">
          Connection test
        </h2>
        <span className="mono dim small">{pathOf(conn)}</span>
      </div>
      <ConnectionChecks settings={settings} conn={conn} setConn={setConn} onContinue={onNext} />
    </section>
  )
}
