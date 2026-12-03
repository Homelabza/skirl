// SPDX-License-Identifier: AGPL-3.0-only

import { useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { Navigate, useNavigate, useSearchParams } from 'react-router'
import { ApiError } from '../api/client.ts'
import { useEventStream } from '../api/events.ts'
import { keys, useMe, useSetupState } from '../api/queries.ts'
import type { SetupSettings, User } from '../api/types.ts'
import { StatusIcon } from '../components/StatusIcon.tsx'
import { ThemeSwitch } from '../components/ThemeSwitch.tsx'
import { Wordmark } from '../components/Wordmark.tsx'
import type { Connection } from '../setup/run.ts'
import { wizardSteps } from '../setup/wizardSteps.ts'
import { StepAddress } from '../setup/StepAddress.tsx'
import { StepAdmin } from '../setup/StepAdmin.tsx'
import { StepConnection } from '../setup/StepConnection.tsx'
import { StepPush } from '../setup/StepPush.tsx'
import { StepTest } from '../setup/StepTest.tsx'
import { useTitle } from '../lib/title.ts'
import { useClientReport } from '../push/useClientReport.ts'
import { Loading } from './Root.tsx'

/**
 * The setup wizard (docs/specs/M5.md, section 6): the first admin account
 * for anyone while there is none, then four more steps for admins only.
 */
export function Setup() {
  useTitle('Setup')
  const state = useSetupState()
  if (!state.data) return <Loading />
  if (state.data.needs_admin) return <Wizard admin={null} settings={null} initial={1} />
  return <AdminWizard />
}

function AdminWizard() {
  const me = useMe()
  // The live stream, as on every signed-in page: step 5's devices turn
  // "Receiving" when the receipt arrives (api/live.ts).
  useEventStream(me.data?.role === 'admin')
  useClientReport()
  const state = useSetupState()
  const qc = useQueryClient()
  const [params] = useSearchParams()
  const settings = state.data?.settings
  const admin = me.data?.role === 'admin'
  useEffect(() => {
    // Signed in after the state was read: read it again, as an admin.
    if (admin && !settings) void qc.invalidateQueries({ queryKey: keys.setup })
  }, [admin, settings, qc])
  if (me.isError && !me.data && !(me.error instanceof ApiError && me.error.status === 401)) {
    return (
      <main className="center-message">
        <p role="alert">The server did not answer. Reload the page to try again.</p>
      </main>
    )
  }
  if (!me.data) return <Loading />
  if (!admin) return <Navigate to="/inbox" replace />
  if (!settings) return <Loading />
  const asked = Number(params.get('step'))
  // Once setup is finished it opens on its last step, the test notification
  // and the phone link, every step ticked: nothing is left to continue.
  const initial = asked >= 2 && asked <= 5 ? asked : settings.completed_at ? 5 : (state.data?.step ?? 2)
  return <Wizard admin={me.data} settings={settings} initial={initial} />
}

function Wizard({ admin, settings, initial }: { admin: User | null; settings: SetupSettings | null; initial: number }) {
  const [step, setStep] = useState(initial)
  const [conn, setConn] = useState<Connection | null>(null)
  const navigate = useNavigate()
  const later = () => navigate('/inbox')
  const list = wizardSteps(admin, settings, conn, step)
  const finished = !!settings?.completed_at
  return (
    <div className="auth wizard">
      <header className="auth-header">
        <Wordmark />
        <div className="auth-header-end">
          <span className="auth-step">Setup · step {step} of 5</span>
          {admin && (
            <button type="button" className="btn btn-ghost btn-small" onClick={later}>
              {finished ? 'Close' : 'Finish later'}
            </button>
          )}
          <ThemeSwitch className="auth-theme" />
        </div>
      </header>
      <main className="auth-main">
        <div className="auth-lead">
          <h1 className="auth-title">
            Five checks,
            <br />
            then you're live.
          </h1>
          <p className="auth-text">No config file. Each step tests itself and tells you what to fix.</p>
          <ol className="wizard-steps">
            {list.map((s) => (
              <li key={s.n} className={`wizard-step${s.n === step ? ' is-current' : ''}${s.done ? ' is-done' : ''}`} aria-current={s.n === step ? 'step' : undefined}>
                {s.done && (s.n !== step || finished) ? (
                  <span className="wizard-step-mark">
                    <StatusIcon kind={s.problem ? 'warning' : 'ok'} />
                  </span>
                ) : (
                  <span className={`wizard-step-num${s.n === step ? ' is-current' : ''}`} aria-hidden="true">
                    {s.n}
                  </span>
                )}
                <div className="wizard-step-text">
                  {admin && s.n >= 2 && (s.done || s.n < step) ? (
                    <button type="button" className="wizard-step-link" onClick={() => setStep(s.n)}>
                      {s.title}
                    </button>
                  ) : (
                    <span className="wizard-step-title">{s.title}</span>
                  )}
                  <span className={`wizard-step-sub${s.n === 2 && settings?.base_url.value ? ' mono' : ''}`}>{s.sub}</span>
                </div>
              </li>
            ))}
          </ol>
        </div>
        {step === 1 || !admin || !settings ? (
          <StepAdmin />
        ) : step === 2 ? (
          <StepAddress settings={settings} onNext={() => setStep(3)} />
        ) : step === 3 ? (
          <StepConnection settings={settings} conn={conn} setConn={setConn} onNext={() => setStep(4)} />
        ) : step === 4 ? (
          <StepPush conn={conn} onNext={() => setStep(5)} />
        ) : (
          <StepTest settings={settings} finished={finished} onAddress={() => setStep(2)} />
        )}
      </main>
    </div>
  )
}
