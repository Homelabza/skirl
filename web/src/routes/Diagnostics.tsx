// SPDX-License-Identifier: AGPL-3.0-only

import { LearnMore } from '../components/LearnMore.tsx'
import { useEffect, useRef, useState } from 'react'
import { useSetupState } from '../api/queries.ts'
import { useAdminDevices, useLastDiagnostics, useRunDiagnostics } from '../api/setup.ts'
import type { ServerCheck, SetupSettings } from '../api/types.ts'
import { AdminDevicesTable } from '../components/AdminDevicesTable.tsx'
import { CheckLine } from '../components/CheckLine.tsx'
import { FixBlock } from '../components/FixBlock.tsx'
import { RecentDeliveries } from '../components/RecentDeliveries.tsx'
import { StatusIcon } from '../components/StatusIcon.tsx'
import { ago } from '../lib/ago.ts'
import { useNow } from '../lib/useNow.ts'
import { useTitle } from '../lib/title.ts'
import { type Probe, type Result, trusted } from '../setup/checks.ts'
import { cardsOf, connectionText } from '../setup/diagnosticsCards.ts'
import { fixFor, proxyFailures } from '../setup/fixes.ts'
import { type Connection, runConnectionChecks } from '../setup/run.ts'
import { needsAttention, serverVerdict, statusLook } from '../setup/serverChecks.ts'
import { ServerSettings } from '../setup/ServerSettings.tsx'
import { hostnameOf, titleOf } from '../setup/titles.ts'
import { ServerCheckLine } from '../setup/StepPush.tsx'
import { ReplacePushKeys } from '../setup/ReplacePushKeys.tsx'
import { TrustProxy } from '../setup/TrustProxy.tsx'
import { Loading } from './Root.tsx'
import { ErrorText } from '../components/ErrorText.tsx'
import { HelpEntry } from '../components/HelpEntry.tsx'
import { checkHelp } from '../help/entries.ts'

/**
 * The Diagnostics page (docs/specs/M5.md, section 7). conn and open are
 * the connection checks' result and the card shown open to start with,
 * for its test (diagnosticsAgree.test.tsx): the page runs the checks itself.
 */
export function Diagnostics({ conn: firstConn = null, open: firstOpen = null }: { conn?: Connection | null; open?: string | null } = {}) {
  useTitle('Diagnostics')
  const setup = useSetupState()
  const last = useLastDiagnostics()
  const run = useRunDiagnostics()
  const devices = useAdminDevices()
  const [conn, setConn] = useState<Connection | null>(firstConn)
  const [open, setOpen] = useState<string | null>(firstOpen)
  const now = useNow(10_000)
  const settings = setup.data?.settings
  const started = useRef(false)
  const browserChecks = (s: SetupSettings, reset = true) => {
    if (reset) setConn(null)
    void runConnectionChecks(s.base_url.value).then(setConn)
  }
  useEffect(() => {
    if (started.current || !settings) return
    started.current = true
    browserChecks(settings, false)
    // The server checks are not run from here: reading them (GET
    // /admin/diagnostics) starts a run nobody asked for when the last is
    // old or missing, which tries only the push services the devices use.
    // Every push service is tried only when an admin presses Run checks
    // again (README.md's Privacy).
  }, [settings])
  if (!settings) return <Loading />

  // The same verdict as Overview's, from the same answer
  // (setup/serverChecks.ts), whose checks on Skirl's own data are worked
  // out as it is now, from the lists below (internal/diagnostics/current.go):
  // a run older than half an hour is not current, and the cards wait for the
  // one under way (docs/specs/T1a.md, section 2).
  const checking = !!last.data?.running || run.isPending
  const verdict = serverVerdict(last.data && { ...last.data, running: checking }, devices.data?.not_receiving ?? 0, now)
  const here = { https: window.location.protocol === 'https:', hostname: window.location.hostname }
  const cards = cardsOf(conn, verdict.checks, checking, here, devices.data?.rows)
  const at = last.data?.last?.at
  const summary = `${verdict.text} ${connectionText(conn, cards)}`
  const openCard = cards.find((c) => c.id === open)
  const installLink = `${settings.base_url.value || window.location.origin}/install`

  return (
    <>
      <header className="page-header diag-header">
        <div className="page-heading">
          <h1 className="page-title">Diagnostics</h1>
          <p className="page-sub">
            {summary} <LearnMore page="diagnostics" />
          </p>
        </div>
        <div className="diag-run">
          {at && (
            <span className="mono small dim">
              checked {ago(at, now)}
              {checking && ' · checking again…'}
            </span>
          )}
          <button
            type="button"
            className="btn btn-outline"
            disabled={checking || !conn}
            onClick={() => {
              run.mutate()
              browserChecks(settings)
            }}
          >
            {checking || !conn ? 'Checking…' : 'Run checks again'}
          </button>
        </div>
      </header>
      {run.isError && (
        <p className="form-error diag-error" role="alert">
          <ErrorText error={run.error} />
        </p>
      )}
      <section className="diag-cards is-checks" aria-label="Checks">
        {cards.map((c) => {
          // Drawn as Overview's line draws the same state (statusLook).
          const look = statusLook(c.status)
          const problem = !!look?.problem
          return (
            <div key={c.id} className={`diag-card${problem ? ' is-problem' : ''}`}>
              <div className="diag-card-label">
                {look && <StatusIcon kind={look.icon} />}
                <span>{c.label}</span>
              </div>
              <span className="diag-card-title">{c.title}</span>
              <span className="diag-card-sub">
                {c.sub} <HelpEntry to={checkHelp(([...c.server, ...c.browser].find(needsAttention) ?? c.server[0] ?? c.browser[0])?.id ?? c.id)} />
              </span>
              {problem && (
                <button type="button" className="btn btn-ghost btn-small diag-card-open" aria-expanded={open === c.id} onClick={() => setOpen(open === c.id ? null : c.id)}>
                  {open === c.id ? 'Hide' : 'What to do'}
                </button>
              )}
              {c.id === 'push' && c.status === 'pass' && <ReplacePushKeys />}
            </div>
          )
        })}
      </section>
      {openCard && (
        <section className="diag-detail" aria-label={`${openCard.label}: what to do`}>
          {openCard.server.map((c) => (
            <ServerCheckLine key={c.id} c={c} />
          ))}
          {openCard.browser.map((r) => (
            <CheckLine key={r.id} check={r.id} status={r.status} title={titleOf(r)} found={r.found} means={r.means} />
          ))}
          {conn && openCard.browser.some((r) => r.trust) && conn.probe && (
            <TrustProxy probe={conn.probe.probe} settings={settings} onDone={() => browserChecks(settings)} />
          )}
          {conn?.probe && narrowable(openCard.server, conn.probe.probe) && (
            // Saving runs the server checks again by itself.
            <TrustProxy narrow probe={conn.probe.probe} settings={settings} onDone={() => browserChecks(settings)} />
          )}
          {conn && <BrowserFix conn={conn} results={openCard.browser} hostname={hostnameOf(settings.base_url.value)} />}
        </section>
      )}
      <div className="diag-body">
        <AdminDevicesTable installLink={installLink} />
        <RecentDeliveries />
        <ServerSettings settings={settings} />
      </div>
    </>
  )
}

/**
 * Whether "Trust only this proxy" can fix the trusted-proxies warning from
 * here: this page came through a proxy the server believes now (AUTH2).
 */
function narrowable(server: ServerCheck[], p: Probe): boolean {
  return server.some((c) => c.id === 'trusted-proxies' && c.status === 'warn') && !!p.remote && !!p.forwarded.for && trusted(p)
}

function BrowserFix({ conn, results, hostname }: { conn: Connection; results: Result[]; hostname: string }) {
  const fix = fixFor(conn.proxy, proxyFailures(results), hostname)
  return fix ? <FixBlock fix={fix} hostname={hostname} /> : null
}
