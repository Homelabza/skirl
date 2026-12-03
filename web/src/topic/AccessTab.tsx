// SPDX-License-Identifier: AGPL-3.0-only

import { type FormEvent, useId, useState } from 'react'
import { ApiError } from '../api/client.ts'
import { usePeople, useSetGrant, useTopicAccess, useUpdateTopic } from '../api/manage.ts'
import type { AccessEntry, Topic, User, Visibility } from '../api/types.ts'
import { Field } from '../components/Field.tsx'
import { VISIBILITY } from '../lib/topics.ts'
import { VISIBILITY_MEANS } from './topicLib.ts'
import { ErrorText } from '../components/ErrorText.tsx'
import { QueryError } from '../components/QueryError.tsx'

const ORDER: Visibility[] = ['private', 'public_read', 'public_write', 'public']

/** Who may read and send without signing in. */
export function VisibilityPicker({ topic }: { topic: Topic }) {
  const id = useId()
  const update = useUpdateTopic(topic.name)
  // The choice shows at once; it goes back if the server refuses it.
  const shown = (update.isPending && update.variables?.visibility) || topic.visibility
  return (
    <fieldset className="visibility" aria-busy={update.isPending}>
      <legend className="section-title">Without signing in</legend>
      {ORDER.map((v) => (
        <div key={v} className="visibility-option">
          <input
            type="radio"
            id={`${id}-${v}`}
            name={`${id}-vis`}
            value={v}
            checked={shown === v}
            aria-describedby={`${id}-${v}-means`}
            onChange={() => !update.isPending && update.mutate({ visibility: v })}
          />
          <span>
            <label className="visibility-name" htmlFor={`${id}-${v}`}>
              {VISIBILITY[v]}
            </label>
            <span className="muted small" id={`${id}-${v}-means`}>
              {VISIBILITY_MEANS[v]}
            </span>
          </span>
        </div>
      ))}
      {update.isError && (
        <p className="form-error" role="alert">
          <ErrorText error={update.error} />
        </p>
      )}
    </fieldset>
  )
}

/** Access: who can read and send, for admins and the topic's creator. */
export function AccessTab({ topic, me }: { topic: Topic; me: User }) {
  const access = useTopicAccess(topic.name, true)
  return (
    <div className="manage">
      <section className="manage-section" aria-labelledby="people-h">
        <h2 className="section-title" id="people-h">
          People
        </h2>
        <p className="muted">Who can read this topic and send to it when signed in. Admins can always do both.</p>
        {access.isPending && <p className="muted">Loading…</p>}
        <QueryError query={access} />
        {access.data && <GrantTable topic={topic.name} rows={access.data} />}
        <AddPerson topic={topic.name} admin={me.role === 'admin'} existing={access.data ?? []} />
      </section>
      <section className="manage-section">
        <VisibilityPicker topic={topic} />
      </section>
    </div>
  )
}

function GrantTable({ topic, rows }: { topic: string; rows: AccessEntry[] }) {
  if (rows.length === 0) return <p className="empty">No one has been given access yet.</p>
  return (
    <div className="table-wrap">
      <table className="diag-table data-table">
        <thead>
          <tr>
            <th scope="col">Person</th>
            <th scope="col">Read</th>
            <th scope="col">Send</th>
            <th scope="col">
              <span className="visually-hidden">Action</span>
            </th>
          </tr>
        </thead>
        <tbody>
          {rows.map((r) => (
            <GrantRow key={r.username} topic={topic} r={r} />
          ))}
        </tbody>
      </table>
    </div>
  )
}

function GrantRow({ topic, r }: { topic: string; r: AccessEntry }) {
  const grant = useSetGrant(topic)
  const who = r.display_name || r.username
  // What was asked shows at once; the list refetch confirms it.
  const now = grant.isPending && grant.variables ? grant.variables : r
  const set = (can_read: boolean, can_publish: boolean) => grant.mutate({ username: r.username, can_read, can_publish })
  return (
    <tr>
      <td data-label="Person">
        <span className="strong">{who}</span>
        {r.display_name && <span className="mono small dim"> {r.username}</span>}
        {r.runs && <span className="small muted cell-sub">Runs this topic</span>}
      </td>
      <td data-label="Read">
        <input type="checkbox" className="check" checked={now.can_read} disabled={grant.isPending} aria-label={`${who} can read`} onChange={(e) => set(e.target.checked, now.can_publish)} />
      </td>
      <td data-label="Send">
        <input type="checkbox" className="check" checked={now.can_publish} disabled={grant.isPending} aria-label={`${who} can send`} onChange={(e) => set(now.can_read, e.target.checked)} />
      </td>
      <td className="diag-action">
        <button type="button" className="btn btn-ghost btn-small" disabled={grant.isPending} onClick={() => set(false, false)} aria-label={`Remove ${who}`}>
          Remove
        </button>
        {grant.isError && (
          <span className="form-error small" role="alert">
            <ErrorText error={grant.error} />
          </span>
        )}
      </td>
    </tr>
  )
}

function AddPerson({ topic, admin, existing }: { topic: string; admin: boolean; existing: AccessEntry[] }) {
  const grant = useSetGrant(topic)
  const people = usePeople(admin)
  const listId = useId()
  const [name, setName] = useState('')
  const [read, setRead] = useState(true)
  const [send, setSend] = useState(false)
  const [added, setAdded] = useState('')
  const submit = (e: FormEvent) => {
    e.preventDefault()
    const username = name.trim().toLowerCase()
    setAdded('')
    grant.mutate(
      { username, can_read: read, can_publish: send },
      {
        onSuccess: () => {
          setName('')
          setAdded(username)
        },
      },
    )
  }
  const choices = people.data?.filter((p) => !existing.some((e) => e.username === p.username)) ?? []
  const notFound = grant.error instanceof ApiError && grant.error.status === 404
  return (
    <form className="manage-form" onSubmit={submit} aria-label="Give someone access">
      <Field label="Add a person" hint="Their user name.">
        {(p) => (
          <input
            {...p}
            className="input mono"
            value={name}
            onChange={(e) => setName(e.target.value)}
            list={admin ? listId : undefined}
            required
            autoComplete="off"
            spellCheck={false}
          />
        )}
      </Field>
      {admin && (
        <datalist id={listId}>
          {choices.map((p) => (
            <option key={p.id} value={p.username}>
              {p.display_name}
            </option>
          ))}
        </datalist>
      )}
      <label className="check-row">
        <input type="checkbox" checked={read} onChange={(e) => setRead(e.target.checked)} />
        <span>Can read</span>
      </label>
      <label className="check-row">
        <input type="checkbox" checked={send} onChange={(e) => setSend(e.target.checked)} />
        <span>Can send</span>
      </label>
      <div>
        <button type="submit" className="btn btn-primary" disabled={grant.isPending || name.trim() === '' || (!read && !send)}>
          Add
        </button>
      </div>
      <p className="form-status" role="status" aria-live="polite">
        {notFound ? <span className="form-error">No one has that user name.</span> : grant.isError ? <span className="form-error"><ErrorText error={grant.error} /></span> : added ? `Added ${added}.` : ''}
      </p>
    </form>
  )
}
