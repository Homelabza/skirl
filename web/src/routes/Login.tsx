// SPDX-License-Identifier: AGPL-3.0-only

import { type FormEvent, useEffect, useState } from 'react'
import { Navigate, useNavigate, useSearchParams } from 'react-router'
import { useQuery } from '@tanstack/react-query'
import { api, ApiError, LOCKED, safeNext } from '../api/client.ts'
import { useLogin, useLogout, useUnlock } from '../api/queries.ts'
import type { User } from '../api/types.ts'
import { errorText } from '../lib/errors.ts'
import { forgetHere, markSignedOut } from '../session/forget.ts'
import { hearTabs, tellTabs } from '../session/lock.ts'
import { AuthLayout, PlainHttpWarning } from './AuthLayout.tsx'
import { Loading } from './Root.tsx'
import { Field } from '../components/Field.tsx'

/**
 * The sign-in screen. A session that locked after a while without use
 * (docs/specs/SEC2.md) comes back here: then it asks only for that
 * person's password, and afterwards the person is back where they were
 * (?next=, also a notification tapped meanwhile).
 */
export function Login() {
  const [params, setParams] = useSearchParams()
  const next = safeNext(params.get('next'))
  const navigate = useNavigate()
  // Already signed in? Then there is nothing to do here. Locked? Unlock.
  const me = useQuery({ queryKey: ['me', 'check'], queryFn: () => api<User>('/auth/me', { allow401: true }), retry: false, gcTime: 0 })
  const refetch = me.refetch

  // Another tab unlocked, locked or signed out: look again.
  useEffect(() => hearTabs(() => void refetch()), [refetch])
  // A notification tapped while locked: open its message after signing in.
  useEffect(() => {
    if (!('serviceWorker' in navigator)) return
    const on = (e: MessageEvent) => {
      const d = e.data as { type?: string; path?: string } | null
      if (d?.type === 'skirl-navigate' && typeof d.path === 'string' && d.path.startsWith('/') && !d.path.startsWith('//')) {
        setParams({ next: d.path }, { replace: true })
      }
    }
    navigator.serviceWorker.addEventListener('message', on)
    navigator.serviceWorker.startMessages()
    return () => navigator.serviceWorker.removeEventListener('message', on)
  }, [setParams])

  if (me.isPending) return <Loading />
  if (me.isSuccess) return <Navigate to={next} replace />
  const err = me.error
  if (err instanceof ApiError && err.code === LOCKED && err.lockedBy) {
    return <Unlock who={err.lockedBy} onDone={() => navigate(next, { replace: true })} onOther={() => void refetch()} />
  }
  return <SignIn onDone={() => navigate(next, { replace: true })} />
}

function SignIn({ onDone }: { onDone: () => void }) {
  const login = useLogin()
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [shared, setShared] = useState(false)
  const submit = (e: FormEvent) => {
    e.preventDefault()
    login.mutate(
      { username, password, shared },
      {
        onSuccess: () => {
          tellTabs({ type: 'unlocked' })
          onDone()
        },
      },
    )
  }
  return (
    <AuthLayout
      lead={
        <>
          <h1 className="auth-title">Sign in.</h1>
          <p className="auth-text">Your inbox, your topics, read state that follows you between devices.</p>
        </>
      }
    >
      <section className="panel auth-panel" aria-labelledby="login-h">
        <div className="panel-head">
          <h2 className="panel-title" id="login-h">
            Account
          </h2>
        </div>
        <form className="panel-body form" onSubmit={submit}>
          <PlainHttpWarning />
          <Field label="Username">
            {(p) => (
              <input {...p} className="input" value={username} onChange={(e) => setUsername(e.target.value)} required autoComplete="username" autoCapitalize="none" spellCheck={false} />
            )}
          </Field>
          <Field label="Password">
            {(p) => (
              <input {...p} className="input" type="password" value={password} onChange={(e) => setPassword(e.target.value)} required autoComplete="current-password" />
            )}
          </Field>
          <label className="check-row">
            <input type="checkbox" checked={shared} onChange={(e) => setShared(e.target.checked)} />
            <span>
              This is a shared computer
              <span className="muted small"> — Skirl locks after 15 minutes without use, signs you out when the browser closes, and sends no notifications here.</span>
            </span>
          </label>
          {login.isError && (
            <p className="form-error" role="alert">
              {errorText(login.error)}
            </p>
          )}
          <div className="form-actions">
            <button type="submit" className="btn btn-primary btn-large" disabled={login.isPending}>
              {login.isPending ? 'Signing in…' : 'Sign in'}
            </button>
          </div>
        </form>
      </section>
    </AuthLayout>
  )
}

/** A locked session: that person's password brings it back. */
function Unlock({ who, onDone, onOther }: { who: { username: string; display_name: string }; onDone: () => void; onOther: () => void }) {
  const unlock = useUnlock()
  const logout = useLogout()
  const [password, setPassword] = useState('')
  const submit = (e: FormEvent) => {
    e.preventDefault()
    unlock.mutate(
      { password },
      {
        onSuccess: () => {
          tellTabs({ type: 'unlocked' })
          onDone()
        },
      },
    )
  }
  // The locked person is signed out here: the app forgets what it kept of
  // them, as Sign out does (session/forget.ts).
  const someoneElse = () => {
    void forgetHere()
    logout.mutate(undefined, {
      onSettled: () => {
        markSignedOut()
        tellTabs({ type: 'signed-out' })
        onOther()
      },
    })
  }
  return (
    <AuthLayout
      lead={
        <>
          <h1 className="auth-title">Locked.</h1>
          <p className="auth-text">Skirl locked after a while without use. Nothing is lost: notifications still arrive, and you go back to where you were.</p>
        </>
      }
    >
      <section className="panel auth-panel" aria-labelledby="unlock-h">
        <div className="panel-head">
          <h2 className="panel-title" id="unlock-h">
            Enter your password
          </h2>
        </div>
        <form className="panel-body form" onSubmit={submit}>
          <PlainHttpWarning />
          <p className="auth-locked-who">
            Signed in as <strong>{who.display_name || who.username}</strong>
            {who.display_name && <span className="muted"> ({who.username})</span>}
          </p>
          {/* For password managers: which account this password is for. */}
          <input type="text" className="visually-hidden" value={who.username} readOnly autoComplete="username" tabIndex={-1} aria-hidden="true" />
          <Field label="Password">
            {(p) => (
              <input {...p} className="input" type="password" value={password} onChange={(e) => setPassword(e.target.value)} required autoComplete="current-password" autoFocus />
            )}
          </Field>
          {unlock.isError && (
            <p className="form-error" role="alert">
              {errorText(unlock.error)}
            </p>
          )}
          <div className="form-actions">
            <button type="submit" className="btn btn-primary btn-large" disabled={unlock.isPending}>
              {unlock.isPending ? 'Unlocking…' : 'Unlock'}
            </button>
            <button type="button" className="btn btn-ghost" onClick={someoneElse} disabled={logout.isPending}>
              Sign out and sign in as someone else
            </button>
          </div>
        </form>
      </section>
    </AuthLayout>
  )
}
