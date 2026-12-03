// SPDX-License-Identifier: AGPL-3.0-only

import { type FormEvent, useState } from 'react'
import { Link, useNavigate } from 'react-router'
import { useAdminTopics, useConsoleSettings, useCreateTopic } from '../api/manage.ts'
import type { Visibility } from '../api/types.ts'
import { Field } from '../components/Field.tsx'
import { ago } from '../lib/ago.ts'
import { VISIBILITY } from '../lib/topics.ts'
import { useNow } from '../lib/useNow.ts'
import { VISIBILITY_MEANS } from '../topic/topicLib.ts'
import { AdminPage } from './AdminPage.tsx'
import { plural } from './format.ts'
import { ErrorText } from '../components/ErrorText.tsx'
import { QueryError } from '../components/QueryError.tsx'

const topicLink = (name: string, tab?: string) => `/topics/${encodeURIComponent(name)}${tab ? `?tab=${tab}` : ''}`

/** Admin → Topics. */
export function AdminTopics() {
  const topics = useAdminTopics()
  const now = useNow(60_000)
  const [adding, setAdding] = useState(false)
  const list = topics.data ?? []
  return (
    <AdminPage
      title="Topics"
      sub={topics.data ? plural(list.length, 'topic', 'topics') : undefined}
      actions={
        <button type="button" className="btn btn-primary" aria-expanded={adding} onClick={() => setAdding(!adding)}>
          {adding ? 'Close' : 'New topic'}
        </button>
      }
    >
      <div className="diag-body">
        {adding && <NewTopic />}
        <QueryError query={topics} />
        {topics.isSuccess && list.length === 0 && <p className="empty">No topics yet.</p>}
        {list.length > 0 && (
          <div className="table-wrap">
            <table className="diag-table data-table">
              <thead>
                <tr>
                  <th scope="col">Name</th>
                  <th scope="col">Without signing in</th>
                  <th scope="col">Keeps</th>
                  <th scope="col">Messages</th>
                  <th scope="col">Subscribers</th>
                  <th scope="col">Last message</th>
                  <th scope="col">
                    <span className="visually-hidden">Links</span>
                  </th>
                </tr>
              </thead>
              <tbody>
                {list.map((t) => (
                  <tr key={t.name}>
                    <td data-label="Name">
                      <Link className="mono strong" to={topicLink(t.name)}>
                        {t.name}
                      </Link>
                      {(t.display_name || t.created_by) && (
                        <span className="small muted cell-sub">{[t.display_name, t.created_by && `made by ${t.created_by}`].filter(Boolean).join(' · ')}</span>
                      )}
                    </td>
                    <td data-label="Without signing in">{VISIBILITY[t.visibility]}</td>
                    <td data-label="Keeps">{plural(t.retention_days, 'day', 'days')}</td>
                    <td data-label="Messages" className="mono">
                      {t.messages}
                    </td>
                    <td data-label="Subscribers" className="mono">
                      {t.subscribers}
                    </td>
                    <td data-label="Last message" className="mono small">
                      {t.last_message_time ? ago(t.last_message_time, now) : 'never'}
                    </td>
                    <td className="diag-action">
                      <Link className="btn btn-ghost btn-small" to={topicLink(t.name, 'access')} aria-label={`Access to ${t.name}`}>
                        Access
                      </Link>
                      <Link className="btn btn-ghost btn-small" to={topicLink(t.name, 'settings')} aria-label={`Settings of ${t.name}`}>
                        Settings
                      </Link>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </AdminPage>
  )
}

function NewTopic() {
  const create = useCreateTopic()
  const settings = useConsoleSettings()
  const navigate = useNavigate()
  const d = settings.data?.defaults
  const [name, setName] = useState('')
  const [display, setDisplay] = useState('')
  const [visibility, setVisibility] = useState<Visibility | ''>('')
  const [days, setDays] = useState('')
  const vis = visibility || d?.visibility || 'private'
  const submit = (e: FormEvent) => {
    e.preventDefault()
    create.mutate(
      { name: name.trim(), display_name: display.trim() || undefined, visibility: vis, retention_days: days ? Number(days) : undefined },
      { onSuccess: (t) => navigate(topicLink(t.name, 'access')) },
    )
  }
  return (
    <section className="diag-section admin-form" aria-labelledby="new-topic-h">
      <h2 className="section-title" id="new-topic-h">
        New topic
      </h2>
      <form className="form admin-grid" onSubmit={submit}>
        <Field label="Name" hint="Letters, digits, - and _. Part of every URL that sends to it.">
          {(p) => (
            <input
              {...p}
              className="input mono"
              value={name}
              onChange={(e) => setName(e.target.value)}
              required
              maxLength={64}
              pattern="[\-_A-Za-z0-9]{1,64}"
              autoComplete="off"
              spellCheck={false}
            />
          )}
        </Field>
        <Field label="Name shown" hint="Optional.">
          {(p) => <input {...p} className="input" value={display} onChange={(e) => setDisplay(e.target.value)} maxLength={128} />}
        </Field>
        <Field label="Without signing in" hint={VISIBILITY_MEANS[vis]}>
          {(p) => (
            <select {...p} className="input select" value={vis} onChange={(e) => setVisibility(e.target.value as Visibility)}>
              {(Object.keys(VISIBILITY) as Visibility[]).map((v) => (
                <option key={v} value={v}>
                  {VISIBILITY[v]}
                </option>
              ))}
            </select>
          )}
        </Field>
        <Field label="Keep messages" hint={`Empty: ${d?.retention_days ?? 30}, the default.`}>
          {(p) => (
            <span className="input-unit">
              <input {...p} className="input" type="number" min={1} max={3650} value={days} onChange={(e) => setDays(e.target.value)} />
              <span className="muted small">days</span>
            </span>
          )}
        </Field>
        <p className="form-status admin-grid-wide" role="status" aria-live="polite">
          {create.isError ? <span className="form-error"><ErrorText error={create.error} /></span> : ''}
        </p>
        <div className="admin-grid-wide">
          <button type="submit" className="btn btn-primary" disabled={create.isPending || name.trim() === ''}>
            Create topic
          </button>
        </div>
      </form>
    </section>
  )
}
