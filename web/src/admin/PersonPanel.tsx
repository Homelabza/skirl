// SPDX-License-Identifier: AGPL-3.0-only

import { type FormEvent, useState } from 'react'
import { useDeletePerson, useSignOutEverywhere, useUpdatePerson } from '../api/manage.ts'
import { sessionKeys, useEndUserSession, useUserSessions } from '../api/sessions.ts'
import { useQueryClient } from '@tanstack/react-query'
import { SessionsList } from '../components/SessionsList.tsx'
import type { Person, User } from '../api/types.ts'
import { CopyButton } from '../components/CopyButton.tsx'
import { Field } from '../components/Field.tsx'
import { unsaved } from '../lib/unsaved.ts'
import { plural, sum } from './format.ts'
import { deleteSummary, generatePassword } from './people.ts'
import { ErrorText } from '../components/ErrorText.tsx'

const LAST_ADMIN = 'The only active admin cannot be demoted, disabled or deleted. Make someone else an admin first.'

/** Editing one person: details, password, sessions, disabling, deleting. */
export function PersonPanel({ person: p, me, lastAdmin, onGone }: { person: Person; me: User; lastAdmin: boolean; onGone: () => void }) {
  const name = p.display_name || p.username
  return (
    <div className="person-panel" role="region" aria-label={`Edit ${p.username}`}>
      {lastAdmin && <p className="note">{LAST_ADMIN}</p>}
      <Details person={p} lastAdmin={lastAdmin} />
      <ResetPassword person={p} />
      <Sessions person={p} self={p.id === me.id} />
      <Danger person={p} name={name} lastAdmin={lastAdmin} onGone={onGone} />
    </div>
  )
}

function Details({ person: p, lastAdmin }: { person: Person; lastAdmin: boolean }) {
  const update = useUpdatePerson()
  const [display, setDisplay] = useState(p.display_name)
  const [role, setRole] = useState(p.role)
  const [canCreate, setCanCreate] = useState(p.can_create_topics)
  const [saved, setSaved] = useState(false)
  const next = { display_name: display.trim(), role, can_create_topics: canCreate }
  const dirty = unsaved(next, { display_name: p.display_name, role: p.role, can_create_topics: p.can_create_topics })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    setSaved(false)
    update.mutate({ id: p.id, change: next }, { onSuccess: () => setSaved(true) })
  }
  return (
    <form className="form admin-grid" onSubmit={submit} aria-label={`Details of ${p.username}`}>
      <Field label="Display name">
        {(f) => <input {...f} className="input" value={display} onChange={(e) => setDisplay(e.target.value)} maxLength={128} />}
      </Field>
      <Field label="Role" hint={lastAdmin ? 'The only active admin stays an admin.' : undefined}>
        {(f) => (
          <select {...f} className="input select" value={role} disabled={lastAdmin} onChange={(e) => setRole(e.target.value as Person['role'])}>
            <option value="member">Member</option>
            <option value="admin">Admin</option>
          </select>
        )}
      </Field>
      <label className="check-row admin-grid-wide">
        <input type="checkbox" checked={canCreate} onChange={(e) => setCanCreate(e.target.checked)} />
        <span>May create topics. Topics they made stay theirs to run either way.</span>
      </label>
      <p className="form-status admin-grid-wide" role="status" aria-live="polite">
        {update.isError ? <span className="form-error"><ErrorText error={update.error} /></span> : saved ? 'Saved.' : ''}
      </p>
      <div className="admin-grid-wide">
        <button type="submit" className="btn btn-primary btn-small" disabled={update.isPending || !dirty}>
          Save
        </button>
      </div>
    </form>
  )
}

function ResetPassword({ person: p }: { person: Person }) {
  const update = useUpdatePerson()
  const [password, setPassword] = useState('')
  const [set, setSet] = useState('')
  const submit = (e: FormEvent) => {
    e.preventDefault()
    const pw = password
    update.mutate(
      { id: p.id, change: { password: pw } },
      {
        onSuccess: () => {
          setSet(pw)
          setPassword('')
        },
      },
    )
  }
  return (
    <form className="form person-block" onSubmit={submit} aria-label={`Reset the password of ${p.username}`}>
      <h3 className="subsection-title">Reset password</h3>
      <p className="muted small">Signs them out everywhere. Their tokens keep working: revoke any they do not know under Tokens. Give them the new password yourself.</p>
      <Field label="New password">
        {(f) => (
          <div className="input-row">
            <input {...f} className="input mono" type="text" value={password} onChange={(e) => setPassword(e.target.value)} minLength={8} autoComplete="new-password" spellCheck={false} />
            <button type="button" className="btn btn-outline" onClick={() => setPassword(generatePassword())}>
              Generate
            </button>
          </div>
        )}
      </Field>
      {set && (
        <div className="secret-row" role="status">
          <span className="small">Password set:</span>
          <code className="mono secret-value">{set}</code>
          <CopyButton text={set} label="Copy" />
        </div>
      )}
      {update.isError && <p className="form-error"><ErrorText error={update.error} /></p>}
      <div>
        <button type="submit" className="btn btn-outline btn-small" disabled={update.isPending || password.length < 8}>
          Set password
        </button>
      </div>
    </form>
  )
}

function Sessions({ person: p, self }: { person: Person; self: boolean }) {
  const out = useSignOutEverywhere()
  const qc = useQueryClient()
  const sessions = useUserSessions(p.id)
  const end = useEndUserSession(p.id)
  return (
    <div className="person-block">
      <h3 className="subsection-title">Sessions</h3>
      <p className="muted small">
        Where {self ? 'you are' : 'they are'} signed in. Ending a session stops notifications to the devices it set up at once. The
        installed app never locks; a browser tab locks as Admin → Settings → Sign-in says.
      </p>
      {sessions.data && <SessionsList sessions={sessions.data} onEnd={(id) => end.mutate(id)} ending={end.isPending} self={false} />}
      {(sessions.error ?? end.error) && (
        <p className="form-error">
          <ErrorText error={sessions.error ?? end.error} />
        </p>
      )}
      <p className="muted small">
        Sign out everywhere ends every session {self ? 'of yours, this one too' : 'they have'}, with their devices. It does not change the
        password or touch any token, those made in the app included: reset the password above, and revoke tokens under Tokens.
      </p>
      <div className="person-actions">
        <button
          type="button"
          className="btn btn-outline btn-small"
          disabled={out.isPending}
          onClick={() => out.mutate(p.id, { onSettled: () => void qc.invalidateQueries({ queryKey: sessionKeys.of(p.id) }) })}
        >
          Sign out everywhere
        </button>
        <span className="small muted" role="status">
          {out.isError ? <span className="form-error"><ErrorText error={out.error} /></span> : out.isSuccess ? 'Signed out of every session.' : ''}
        </span>
      </div>
    </div>
  )
}

function Danger({ person: p, name, lastAdmin, onGone }: { person: Person; name: string; lastAdmin: boolean; onGone: () => void }) {
  const update = useUpdatePerson()
  const del = useDeletePerson()
  const [confirm, setConfirm] = useState(false)
  const devices = sum(p.devices)
  const failed = update.error ?? del.error
  const summary = deleteSummary(p)
  return (
    <div className="person-block">
      <h3 className="subsection-title">{p.disabled ? 'Disabled' : 'Disable or delete'}</h3>
      <p className="muted small">
        {p.disabled
          ? 'They cannot sign in, and their tokens do not work, until enabled again.'
          : 'Disabling stops their sign-in and tokens and keeps everything else.'}{' '}
        Deleting removes {name} with {plural(p.tokens, 'token', 'tokens')}, {plural(devices, 'device', 'devices')} and their subscriptions; their messages and files stay.
      </p>
      {confirm && (
        <p className="note small" role="alert">
          <strong>Delete {p.username}? It cannot be undone.</strong> {summary.goes} {summary.stays}
        </p>
      )}
      <div className="person-actions">
        <button
          type="button"
          className="btn btn-outline btn-small"
          disabled={update.isPending || (lastAdmin && !p.disabled)}
          onClick={() => update.mutate({ id: p.id, change: { disabled: !p.disabled } })}
        >
          {p.disabled ? 'Enable' : 'Disable'}
        </button>
        {confirm ? (
          <>
            <button type="button" className="btn btn-danger btn-small" disabled={del.isPending} onClick={() => del.mutate(p.id, { onSuccess: onGone })}>
              Delete {p.username} now
            </button>
            <button type="button" className="btn btn-ghost btn-small" onClick={() => setConfirm(false)}>
              Cancel
            </button>
          </>
        ) : (
          <button type="button" className="btn btn-outline btn-small" disabled={lastAdmin} onClick={() => setConfirm(true)}>
            Delete
          </button>
        )}
      </div>
      {failed && <p className="form-error"><ErrorText error={failed} /></p>}
    </div>
  )
}
