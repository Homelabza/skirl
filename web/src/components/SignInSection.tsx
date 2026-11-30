// SPDX-License-Identifier: AGPL-3.0-only

import { useState } from 'react'
import { useEndSession, useSessions, useSetLock } from '../api/sessions.ts'
import type { User } from '../api/types.ts'
import { KIND_RULE, KIND_TEXT, LOCK_CHOICES, lockText } from '../session/labels.ts'
import { ErrorText } from './ErrorText.tsx'
import { Field } from './Field.tsx'
import { SessionsList } from './SessionsList.tsx'
import { useSignOut } from './useSignOut.ts'

/**
 * Settings → Sign-in and sessions (docs/specs/SEC2.md): this browser's
 * kind of sign-in, the person's own "Lock after" (only shorter than the
 * server's), and every session of theirs, each one to end.
 */
export function SignInSection({ user }: { user: User }) {
  const s = user.session
  const setLock = useSetLock()
  const sessions = useSessions()
  const end = useEndSession()
  const signOut = useSignOut()
  const [saved, setSaved] = useState(false)
  const server = s?.server_lock_after ?? 0
  const choices = LOCK_CHOICES.filter((c) => server === 0 || c < server)
  const onEnd = (id: string) => {
    if (sessions.data?.find((x) => x.id === id)?.current) signOut()
    else end.mutate(id)
  }
  return (
    <>
      <section className="settings-section" aria-labelledby="this-h">
        <h2 className="section-title" id="this-h">
          This browser
        </h2>
        {s && (
          <p className="muted">
            <strong>{KIND_TEXT[s.kind]}.</strong> {KIND_RULE[s.kind]}
            {s.kind === 'browser' || s.kind === 'legacy'
              ? s.lock_after
                ? ` It locks after ${lockText(s.lock_after)} without use.`
                : ' It does not lock.'
              : ''}
          </p>
        )}
        <p className="muted small">
          A lock is not a sign-out: notifications keep arriving, and after your password you are back where you were. Signing out, or ending
          a session below, stops notifications to that browser at once.
        </p>
      </section>
      <section className="settings-section" aria-labelledby="lock-h">
        <h2 className="section-title" id="lock-h">
          Lock after
        </h2>
        <form className="form settings-form" onSubmit={(e) => e.preventDefault()}>
          <Field
            label="Lock after"
            hint={
              server
                ? `How long a browser tab of yours may go unused before Skirl asks for your password. The server locks after ${lockText(server)}; you may choose shorter. The installed app never locks.`
                : 'How long a browser tab of yours may go unused before Skirl asks for your password. The installed app never locks.'
            }
          >
            {(p) => (
              <select
                {...p}
                className="input select"
                value={s?.own_lock_after ?? 0}
                disabled={setLock.isPending || !s}
                onChange={(e) => {
                  setSaved(false)
                  setLock.mutate(Number(e.target.value), { onSuccess: () => setSaved(true) })
                }}
              >
                <option value={0}>{server ? `As the server: ${lockText(server)}` : 'Never'}</option>
                {choices.map((c) => (
                  <option key={c} value={c}>
                    {lockText(c)}
                  </option>
                ))}
              </select>
            )}
          </Field>
          <p className="form-status" role="status" aria-live="polite">
            {setLock.isError ? (
              <span className="form-error">
                <ErrorText error={setLock.error} />
              </span>
            ) : saved ? (
              'Saved.'
            ) : (
              ''
            )}
          </p>
        </form>
      </section>
      <section className="settings-section" aria-labelledby="sessions-h">
        <h2 className="section-title" id="sessions-h">
          Where you are signed in
        </h2>
        {sessions.isError && (
          <p className="form-error">
            <ErrorText error={sessions.error} />
          </p>
        )}
        {sessions.data && <SessionsList sessions={sessions.data} onEnd={onEnd} ending={end.isPending} self />}
        {end.isError && (
          <p className="form-error">
            <ErrorText error={end.error} />
          </p>
        )}
      </section>
    </>
  )
}
