// SPDX-License-Identifier: AGPL-3.0-only

import { type FormEvent, lazy, Suspense, useState } from 'react'
import { Link, Navigate, useLocation, useOutletContext, useParams } from 'react-router'
import { useTokens } from '../api/manage.ts'
import { useDevices } from '../api/push.ts'
import { useQuietHours } from '../api/quiet.ts'
import { useChangePassword } from '../api/queries.ts'
import type { Token, User } from '../api/types.ts'
import { DevicesList } from '../components/DevicesList.tsx'
import { Field } from '../components/Field.tsx'
import { LeaveGuard } from '../components/LeaveGuard.tsx'
import { NotificationsCard } from '../components/NotificationsCard.tsx'
import { QuietHoursSection } from '../components/QuietHoursSection.tsx'
import { BackLink, SettingsList, SettingsRow } from '../components/SettingsList.tsx'
import { ThemeSwitch } from '../components/ThemeSwitch.tsx'
import { TokensBefore } from '../components/TokensBefore.tsx'
import { TokensSection } from '../components/TokensSection.tsx'
import { useSignOut } from '../components/useSignOut.ts'
import { useTitle } from '../lib/title.ts'
import { tokenState } from '../lib/tokens.ts'
import { useNow } from '../lib/useNow.ts'
import type { CardState } from '../push/state.ts'
import { usePush } from '../push/usePush.ts'
import { ErrorText } from '../components/ErrorText.tsx'
import { HelpEntry } from '../components/HelpEntry.tsx'
import { settingsHelp } from '../help/entries.ts'
import { SignInSection } from '../components/SignInSection.tsx'
import { KIND_TEXT, lockText } from '../session/labels.ts'

// Action buttons (SEC2, XSS2) is its own chunk: it reads this browser's
// Cache Storage, which only that page needs.
const ActionsSection = lazy(() => import('../components/ActionsSection.tsx'))

// The signed-in user's Settings had eight sections on one page; like
// Admin → Settings (docs/specs/T1a-ui.md, section 1) it is now a list of
// them, each on its own page, /settings/<section>. Theme and Sign out are
// one click each and stay on the list.

const SECTIONS = [
  { id: 'notifications', title: 'Notifications', what: 'Alerts on this device, even when Skirl is closed.' },
  { id: 'quiet-hours', title: 'Quiet hours', what: 'Times your devices stay silent, except for the priority you choose.' },
  { id: 'devices', title: 'Devices', what: 'Where your notifications go.' },
  { id: 'tokens', title: 'Access tokens', what: 'For scripts and apps that send or read without your password.' },
  { id: 'actions', title: 'Action buttons', what: 'Addresses buttons may call from this browser without asking.' },
  { id: 'password', title: 'Password', what: 'Change the password you sign in with. Your other sessions are signed out, and you choose which older tokens to revoke.' },
  { id: 'sign-in', title: 'Sign-in and sessions', what: 'When Skirl locks after a while without use, and where you are signed in.' },
] as const

const PUSH_NOW: Record<CardState, string> = {
  on: 'On in this browser',
  ask: 'Off in this browser',
  blocked: 'Blocked for this site',
  'needs-https': 'Need HTTPS',
  install: 'Add Skirl to the Home Screen first',
  unsupported: 'Not in this browser',
}

const count = (n: number, one: string, many: string) => (n === 0 ? 'None yet' : `${n} ${n === 1 ? one : many}`)

/**
 * Who is signed in, as the lock screen says it (routes/Login.tsx): the name
 * shown, the user name in brackets when that differs, and the admin role in
 * words, never in the same brackets ("Signed in as admin (admin)").
 */
export function SignedInAs({ user }: { user: Pick<User, 'username' | 'display_name' | 'role'> }) {
  return (
    <>
      Signed in as <strong>{user.display_name || user.username}</strong>
      {user.display_name && <span className="muted"> ({user.username})</span>}
      {user.role === 'admin' && ', an admin'}
    </>
  )
}

export function Settings() {
  const user = useOutletContext<User>()
  const location = useLocation()
  const signOut = useSignOut()
  const push = usePush()
  const quiet = useQuietHours()
  const devices = useDevices()
  const tokens = useTokens()
  const clock = useNow(60_000)
  useTitle('Settings')
  // Older links pointed at the notifications card on the one long page.
  if (location.hash === '#notifications') return <Navigate to="/settings/notifications" replace />
  const nowSec = clock.getTime() / 1000
  const now: Record<(typeof SECTIONS)[number]['id'], string | undefined> = {
    notifications: push.loaded ? PUSH_NOW[push.state] : undefined,
    'quiet-hours': quiet.data ? (quiet.data.enabled ? `${quiet.data.from} to ${quiet.data.to}, ${quiet.data.days.length === 7 ? 'every day' : `${quiet.data.days.length} days a week`}` : 'Off') : undefined,
    devices: devices.data ? count(devices.data.length, 'device', 'devices') : undefined,
    tokens: tokens.data ? count(tokens.data.filter((t) => tokenState(t, nowSec) === 'active').length, 'token', 'tokens') : undefined,
    actions: undefined,
    password: undefined,
    'sign-in': user.session ? (user.session.lock_after ? `Locks after ${lockText(user.session.lock_after)}` : KIND_TEXT[user.session.kind]) : undefined,
  }
  return (
    <>
      <header className="page-header">
        <div className="page-heading">
          <h1 className="page-title">Settings</h1>
          <p className="page-sub">
            <SignedInAs user={user} />
          </p>
        </div>
      </header>
      <div className="settings">
        <SettingsList label="Settings">
          {SECTIONS.map((s) => (
            <SettingsRow key={s.id} to={`/settings/${s.id}`} title={s.title} what={s.what} now={now[s.id]} />
          ))}
          {user.role === 'admin' && <SettingsRow to="/admin" title="Admin" what="People, topics, tokens, the delivery log, the server's checks and its settings." />}
          {/* The tab bar on a phone has no Help: here is its way in. */}
          <SettingsRow to="/help" title="Help" what="How everything works, and what to do when something does not." />
        </SettingsList>
        <section className="settings-section" aria-labelledby="theme-h">
          <h2 className="section-title" id="theme-h">
            Theme
          </h2>
          <p className="muted">System follows this device's setting.</p>
          <ThemeSwitch className="settings-theme" />
        </section>
        <section className="settings-section" aria-labelledby="out-h">
          <h2 className="section-title" id="out-h">
            Sign out
          </h2>
          <p className="muted">Ends this session and stops notifications to this browser at once. Sign in again here and they come back. Other devices stay signed in.</p>
          <div>
            <button type="button" className="btn btn-outline" onClick={signOut}>
              Sign out
            </button>
          </div>
        </section>
      </div>
    </>
  )
}

/** One section of Settings on its own page. */
export function SettingsSection() {
  const user = useOutletContext<User>()
  const { section = '' } = useParams()
  const found = SECTIONS.find((s) => s.id === section)
  useTitle(found?.title ?? 'Settings')
  return (
    <>
      <header className="page-header">
        <div className="page-heading">
          <BackLink to="/settings">Settings</BackLink>
          <h1 className="page-title">{found?.title ?? 'No such settings page'}</h1>
          {found && (
            <p className="page-sub">
              <HelpEntry to={settingsHelp(`user/${found.id}`)} />
            </p>
          )}
        </div>
      </header>
      <div className="settings">
        {section === 'notifications' && <NotificationsCard />}
        {section === 'quiet-hours' && <QuietHoursSection ownPage />}
        {section === 'devices' && (
          <section className="settings-section" aria-labelledby="devices-h">
            <h2 className="visually-hidden" id="devices-h">
              Devices
            </h2>
            <p className="muted">Where your notifications go. Removing a device stops them there.</p>
            <DevicesList />
          </section>
        )}
        {section === 'tokens' && <TokensSection ownPage />}
        {section === 'actions' && <ActionsOwnPage />}
        {section === 'password' && <PasswordForm />}
        {section === 'sign-in' && <SignInSection user={user} />}
        {!found && (
          <p className="muted">
            <Link to="/settings">All the settings</Link>
          </p>
        )}
      </div>
    </>
  )
}

/** Settings → Action buttons, for the signed-in person. */
function ActionsOwnPage() {
  const user = useOutletContext<User>()
  return (
    <Suspense fallback={<p className="muted">Loading…</p>}>
      <ActionsSection user={user.id} />
    </Suspense>
  )
}

function PasswordForm() {
  const change = useChangePassword()
  const [current, setCurrent] = useState('')
  const [next, setNext] = useState('')
  const [again, setAgain] = useState('')
  const [done, setDone] = useState(false)
  // The tokens made before the change, to ask about (SEC3, AUTH7).
  const [before, setBefore] = useState<Token[]>([])
  const mismatch = again !== '' && next !== again
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (mismatch) return
    setDone(false)
    change.mutate(
      { current, new: next },
      {
        onSuccess: (res) => {
          setCurrent('')
          setNext('')
          setAgain('')
          setDone(true)
          setBefore(res?.tokens_before ?? [])
        },
      },
    )
  }
  return (
    <section className="settings-section" aria-labelledby="pw-h">
      <h2 className="visually-hidden" id="pw-h">
        Change password
      </h2>
      <p className="muted">Your other sessions are signed out, and you are asked whether to revoke the tokens made before.</p>
      <form className="form settings-form" onSubmit={submit}>
        <LeaveGuard dirty={current !== '' || next !== '' || again !== ''} />
        <Field label="Current password">
          {(p) => (
            <input {...p} className="input" type="password" value={current} onChange={(e) => setCurrent(e.target.value)} required autoComplete="current-password" />
          )}
        </Field>
        <Field label="New password">
          {(p) => (
            <input {...p} className="input" type="password" value={next} onChange={(e) => setNext(e.target.value)} required minLength={8} autoComplete="new-password" />
          )}
        </Field>
        <Field label="New password again">
          {(p) => (
            <input {...p} className="input" type="password" value={again} onChange={(e) => setAgain(e.target.value)} required autoComplete="new-password" aria-invalid={mismatch} />
          )}
        </Field>
        <p className="form-status" role="status" aria-live="polite">
          {mismatch ? (
            <span className="form-error">The new passwords differ.</span>
          ) : change.isError ? (
            <span className="form-error"><ErrorText error={change.error} /></span>
          ) : done ? (
            'Password changed.'
          ) : (
            ''
          )}
        </p>
        <div>
          <button type="submit" className="btn btn-primary" disabled={change.isPending || mismatch}>
            Change password
          </button>
        </div>
      </form>
      {before.length > 0 && <TokensBefore tokens={before} onDone={() => setBefore([])} />}
    </section>
  )
}
