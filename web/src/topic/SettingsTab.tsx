// SPDX-License-Identifier: AGPL-3.0-only

import { unsaved } from '../lib/unsaved.ts'
import { useSynced } from '../lib/useSynced.ts'
import { type FormEvent, useState } from 'react'
import { useNavigate } from 'react-router'
import { useDeleteTopic, useUpdateTopic } from '../api/manage.ts'
import type { Topic, Visibility } from '../api/types.ts'
import { Field } from '../components/Field.tsx'
import { VISIBILITY } from '../lib/topics.ts'
import { groupingOf, groupingValues, quietOk, VISIBILITY_MEANS } from './topicLib.ts'
import { ErrorText } from '../components/ErrorText.tsx'
import { GroupingFields } from './GroupingFields.tsx'

/** A topic's settings: name shown, retention, visibility, grouping repeats, and deleting it. */
export function SettingsTab({ topic }: { topic: Topic }) {
  return (
    <div className="manage">
      <TopicForm topic={topic} />
      <DeleteTopic topic={topic} />
    </div>
  )
}

function TopicForm({ topic }: { topic: Topic }) {
  const update = useUpdateTopic(topic.name)
  const [display, setDisplay] = useSynced(topic.display_name)
  const [days, setDays] = useSynced(String(topic.retention_days))
  const [visibility, setVisibility] = useSynced<Visibility>(topic.visibility)
  // Grouping repeats (RC7), where the server has it: a server that does not
  // refuses a field it does not know.
  const kept = topic.grouping
  const [grouping, setGrouping] = useSynced(kept ? groupingValues(kept) : null)
  const [saved, setSaved] = useState(false)
  const n = Number(days)
  const daysOk = Number.isInteger(n) && n >= 1 && n <= 3650
  const groupingOk = !grouping || quietOk(grouping.quiet)
  const next = { display_name: display.trim(), retention_days: n, visibility, grouping: grouping && kept ? groupingOf(grouping, kept) : undefined }
  const dirty = unsaved(next, { display_name: topic.display_name, retention_days: topic.retention_days, visibility: topic.visibility, grouping: kept })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    setSaved(false)
    update.mutate(next, { onSuccess: () => setSaved(true) })
  }
  return (
    <section className="manage-section" aria-labelledby="topic-settings-h">
      <h2 className="section-title" id="topic-settings-h">
        Topic
      </h2>
      <form className="form settings-form" onSubmit={submit}>
        <Field label="Name shown" hint="Next to the topic's name in lists. Optional.">
          {(p) => <input {...p} className="input" value={display} onChange={(e) => setDisplay(e.target.value)} maxLength={128} />}
        </Field>
        <Field label="Keep messages" hint="1 to 3650. Applies to messages sent from now on.">
          {(p) => (
            <span className="input-unit">
              <input {...p} className="input" type="number" min={1} max={3650} step={1} value={days} onChange={(e) => setDays(e.target.value)} required aria-invalid={!daysOk} />
              <span className="muted small">days</span>
            </span>
          )}
        </Field>
        <Field label="Without signing in" hint={VISIBILITY_MEANS[visibility]}>
          {(p) => (
            <select {...p} className="input select" value={visibility} onChange={(e) => setVisibility(e.target.value as Visibility)}>
              {(Object.keys(VISIBILITY) as Visibility[]).map((v) => (
                <option key={v} value={v}>
                  {VISIBILITY[v]}
                </option>
              ))}
            </select>
          )}
        </Field>
        {grouping && <GroupingFields value={grouping} onChange={setGrouping} />}
        <p className="form-status" role="status" aria-live="polite">
          {update.isError ? <span className="form-error"><ErrorText error={update.error} /></span> : saved ? 'Saved.' : ''}
        </p>
        <div>
          <button type="submit" className="btn btn-primary" disabled={update.isPending || !daysOk || !groupingOk || !dirty}>
            Save
          </button>
        </div>
      </form>
    </section>
  )
}

function DeleteTopic({ topic }: { topic: Topic }) {
  const del = useDeleteTopic(topic.name)
  const navigate = useNavigate()
  const [typed, setTyped] = useState('')
  const n = topic.messages ?? 0
  const matches = typed.trim() === topic.name
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (matches) del.mutate(undefined, { onSuccess: () => navigate('/topics', { replace: true }) })
  }
  return (
    <section className="manage-section danger" aria-labelledby="delete-h">
      <h2 className="section-title" id="delete-h">
        Delete topic
      </h2>
      <p className="muted">
        {n === 0
          ? 'It holds no messages. Everyone’s access to it, their subscriptions and the tokens limited to it go with it.'
          : `Its ${n} ${n === 1 ? 'message goes' : 'messages go'} with it, as do everyone’s access to it, their subscriptions and the tokens limited to it.`}{' '}
        Anything still sending to it gets an error, or makes a new topic if it may create one.
      </p>
      <form className="form settings-form" onSubmit={submit}>
        <Field
          label={
            <>
              Type <span className="literal">{topic.name}</span> to confirm
            </>
          }
        >
          {(p) => <input {...p} className="input mono" value={typed} onChange={(e) => setTyped(e.target.value)} autoComplete="off" spellCheck={false} />}
        </Field>
        {del.isError && (
          <p className="form-error" role="alert">
            <ErrorText error={del.error} />
          </p>
        )}
        <div>
          <button type="submit" className="btn btn-danger" disabled={!matches || del.isPending}>
            {del.isPending ? 'Deleting…' : 'Delete topic'}
          </button>
        </div>
      </form>
    </section>
  )
}
