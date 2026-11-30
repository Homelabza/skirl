// SPDX-License-Identifier: AGPL-3.0-only

import { type FormEvent, Fragment, useState } from 'react'
import { useOutletContext } from 'react-router'
import { useConsoleSettings, useCreatePerson, usePeople } from '../api/manage.ts'
import type { User } from '../api/types.ts'
import { CopyButton } from '../components/CopyButton.tsx'
import { Field } from '../components/Field.tsx'
import { StatusIcon } from '../components/StatusIcon.tsx'
import { ago } from '../lib/ago.ts'
import { useNow } from '../lib/useNow.ts'
import { AdminPage } from './AdminPage.tsx'
import { devicesText, plural } from './format.ts'
import { activeAdmins, generatePassword } from './people.ts'
import { PersonPanel } from './PersonPanel.tsx'
import { ErrorText } from '../components/ErrorText.tsx'

/** Admin → People. */
export function People() {
  const me = useOutletContext<User>()
  const people = usePeople()
  const now = useNow(60_000)
  const [open, setOpen] = useState<number | null>(null)
  const [adding, setAdding] = useState(false)
  const list = people.data ?? []
  const admins = activeAdmins(list)
  return (
    <AdminPage
      title="People"
      sub={people.data ? `${plural(list.length, 'person', 'people')}, ${plural(admins, 'active admin', 'active admins')}` : undefined}
      actions={
        <button type="button" className="btn btn-primary" aria-expanded={adding} onClick={() => setAdding(!adding)}>
          {adding ? 'Close' : 'Add person'}
        </button>
      }
    >
      <div className="diag-body">
        {adding && <AddPerson onDone={() => setAdding(false)} />}
        {people.isError && <p className="form-error"><ErrorText error={people.error} /></p>}
        {people.isPending && <p className="muted">Loading…</p>}
        {list.length > 0 && (
          <div className="table-wrap">
            <table className="diag-table data-table">
              <thead>
                <tr>
                  <th scope="col">Name</th>
                  <th scope="col">Role</th>
                  <th scope="col">State</th>
                  <th scope="col">Last sign-in</th>
                  <th scope="col">Devices</th>
                  <th scope="col">Tokens</th>
                  <th scope="col">
                    <span className="visually-hidden">Action</span>
                  </th>
                </tr>
              </thead>
              <tbody>
                {list.map((p) => (
                  <Fragment key={p.id}>
                    <tr className={p.disabled ? 'is-muted' : undefined}>
                      <td data-label="Name">
                        <span className="strong">{p.display_name || p.username}</span>
                        <span className="mono small dim cell-sub">
                          {p.username}
                          {p.id === me.id ? ' (you)' : ''}
                        </span>
                      </td>
                      <td data-label="Role">{p.role === 'admin' ? 'Admin' : 'Member'}</td>
                      <td data-label="State">
                        <span className="device-status">
                          <StatusIcon kind={p.disabled ? 'failed' : 'ok'} />
                          <span>{p.disabled ? 'Disabled' : 'Active'}</span>
                        </span>
                      </td>
                      <td data-label="Last sign-in" className="mono small">
                        {p.last_login_at ? ago(p.last_login_at, now) : 'never'}
                      </td>
                      <td data-label="Devices">{devicesText(p.devices)}</td>
                      <td data-label="Tokens">{p.tokens}</td>
                      <td className="diag-action">
                        <button
                          type="button"
                          className="btn btn-outline btn-small"
                          aria-expanded={open === p.id}
                          aria-label={`${open === p.id ? 'Close' : 'Edit'} ${p.username}`}
                          onClick={() => setOpen(open === p.id ? null : p.id)}
                        >
                          {open === p.id ? 'Close' : 'Edit'}
                        </button>
                      </td>
                    </tr>
                    {open === p.id && (
                      <tr className="panel-row">
                        <td colSpan={7}>
                          <PersonPanel person={p} me={me} lastAdmin={p.role === 'admin' && !p.disabled && admins === 1} onGone={() => setOpen(null)} />
                        </td>
                      </tr>
                    )}
                  </Fragment>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </AdminPage>
  )
}

function AddPerson({ onDone }: { onDone: () => void }) {
  const create = useCreatePerson()
  const settings = useConsoleSettings()
  const [username, setUsername] = useState('')
  const [display, setDisplay] = useState('')
  const [role, setRole] = useState<'member' | 'admin'>('member')
  const [canCreate, setCanCreate] = useState<boolean | null>(null)
  const [password, setPassword] = useState('')
  const [added, setAdded] = useState<{ username: string; password: string } | null>(null)
  const create_ = canCreate ?? settings.data?.defaults.can_create_topics ?? true
  const submit = (e: FormEvent) => {
    e.preventDefault()
    const u = username.trim().toLowerCase()
    create.mutate(
      { username: u, display_name: display.trim(), role, can_create_topics: create_, password },
      {
        onSuccess: () => {
          setAdded({ username: u, password })
          setUsername('')
          setDisplay('')
          setPassword('')
          setCanCreate(null)
        },
      },
    )
  }
  return (
    <section className="diag-section admin-form" aria-labelledby="add-h">
      <h2 className="section-title" id="add-h">
        Add person
      </h2>
      {added && (
        <div className="secret-once" role="status">
          <p className="strong">Added {added.username}. Give them their password now; it is not shown again.</p>
          <div className="secret-row">
            <code className="mono secret-value">{added.password}</code>
            <CopyButton text={added.password} label="Copy password" className="btn btn-primary btn-small" />
          </div>
          <div>
            <button type="button" className="btn btn-ghost btn-small" onClick={onDone}>
              Done
            </button>
          </div>
        </div>
      )}
      <form className="form admin-grid" onSubmit={submit}>
        <Field label="User name" hint="a-z, 0-9, _, . and -. They sign in with it.">
          {(p) => (
            <input {...p} className="input mono" value={username} onChange={(e) => setUsername(e.target.value)} required maxLength={64} autoComplete="off" spellCheck={false} />
          )}
        </Field>
        <Field label="Display name" hint="Optional.">
          {(p) => <input {...p} className="input" value={display} onChange={(e) => setDisplay(e.target.value)} maxLength={128} autoComplete="off" />}
        </Field>
        <Field label="Role" hint="Admins can do everything here.">
          {(p) => (
            <select {...p} className="input select" value={role} onChange={(e) => setRole(e.target.value as 'member' | 'admin')}>
              <option value="member">Member</option>
              <option value="admin">Admin</option>
            </select>
          )}
        </Field>
        <Field label="Initial password" hint="8 characters or more. They can change it in Settings.">
          {(p) => (
            <div className="input-row">
              <input
                {...p}
                className="input mono"
                type="text"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                required
                minLength={8}
                autoComplete="new-password"
                spellCheck={false}
              />
              <button type="button" className="btn btn-outline" onClick={() => setPassword(generatePassword())}>
                Generate
              </button>
            </div>
          )}
        </Field>
        <label className="check-row admin-grid-wide">
          <input type="checkbox" checked={create_} onChange={(e) => setCanCreate(e.target.checked)} />
          <span>May create topics (by sending to a new name, or here)</span>
        </label>
        <p className="form-status admin-grid-wide" role="status" aria-live="polite">
          {create.isError ? <span className="form-error"><ErrorText error={create.error} /></span> : ''}
        </p>
        <div className="admin-grid-wide">
          <button type="submit" className="btn btn-primary" disabled={create.isPending || username.trim() === '' || password.length < 8}>
            Add person
          </button>
        </div>
      </form>
    </section>
  )
}
