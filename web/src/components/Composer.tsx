// SPDX-License-Identifier: AGPL-3.0-only

import { type ClipboardEvent, type DragEvent, type FormEvent, useId, useRef, useState } from 'react'
import { useCompose } from '../api/queries.ts'
import { fileSize } from '../lib/attachments.ts'
import { PRIORITIES, priorityText } from '../lib/priority.ts'
import { Field } from './Field.tsx'
import { ErrorText } from './ErrorText.tsx'

type Props = {
  /** The topic to send to; without one the composer asks for a name. */
  topic?: string
  /**
   * The name its Topic field suggests, when it asks for one: a topic this
   * person may send to, or a free name they may make (lib/firstTopic.ts);
   * none when no name can be known to work.
   */
  suggest?: string | null
  heading: string
  intro?: string
  onSent?: (topic: string) => void
}

/** Send a message: title, text, priority (and a topic name when needed). */
export function Composer({ topic, suggest, heading, intro, onSent }: Props) {
  const id = useId()
  const compose = useCompose()
  const [name, setName] = useState('')
  const [title, setTitle] = useState('')
  const [text, setText] = useState('')
  const [priority, setPriority] = useState(3)
  const [file, setFile] = useState<File | null>(null)
  const [later, setLater] = useState(false)
  const [when, setWhen] = useState('')
  const [scheduledFor, setScheduledFor] = useState<number | null>(null)
  const [dragging, setDragging] = useState(false)
  const [sent, setSent] = useState(false)
  const picker = useRef<HTMLInputElement>(null)
  const target = topic ?? name.trim()
  // A file alone is a message: the server says "You received a file".
  const due = later && when ? Math.floor(new Date(when).getTime() / 1000) : undefined
  const ready = target !== '' && (text.trim() !== '' || file !== null) && (!later || (due !== undefined && Number.isFinite(due)))
  const onPaste = (e: ClipboardEvent) => {
    const f = e.clipboardData.files[0]
    if (f) {
      e.preventDefault()
      setFile(f)
    }
  }
  const onDrop = (e: DragEvent) => {
    e.preventDefault()
    setDragging(false)
    const f = e.dataTransfer.files[0]
    if (f) setFile(f)
  }

  const submit = (e: FormEvent) => {
    e.preventDefault()
    setSent(false)
    setScheduledFor(null)
    compose.mutate(
      {
        topic: target,
        title: title.trim() || undefined,
        message: text,
        priority: priority === 3 ? undefined : priority,
        file: file ?? undefined,
        delay: due,
      },
      {
        onSuccess: (m) => {
          setTitle('')
          setText('')
          setPriority(3)
          setFile(null)
          setSent(true)
          if (due) {
            setScheduledFor(due)
            setLater(false)
            setWhen('')
          }
          onSent?.(m.topic)
        },
      },
    )
  }

  return (
    <form
      className={`composer${dragging ? ' is-dragging' : ''}`}
      onSubmit={submit}
      onPaste={onPaste}
      onDragOver={(e) => {
        if (e.dataTransfer.types.includes('Files')) {
          e.preventDefault()
          setDragging(true)
        }
      }}
      onDragLeave={() => setDragging(false)}
      onDrop={onDrop}
      aria-labelledby={`${id}-h`}
    >
      <h2 className="composer-heading" id={`${id}-h`}>
        {heading}
      </h2>
      {intro && <p className="composer-intro">{intro}</p>}
      {topic === undefined && (
        <Field label="Topic" hint="Letters, digits, - and _. A new name creates the topic.">
          {(p) => (
            <input {...p}
              className="input mono"
              value={name}
              onChange={(e) => setName(e.target.value)}
              required
              maxLength={64}
              pattern="[\-_A-Za-z0-9]{1,64}"
              autoComplete="off"
              spellCheck={false}
              placeholder={suggest ?? undefined}
            />
          )}
        </Field>
      )}
      <Field label="Title">
        {(p) => (
          <input {...p} className="input" value={title} onChange={(e) => setTitle(e.target.value)} maxLength={1024} />
        )}
      </Field>
      <Field label="Text">
        {(p) => (
          <textarea {...p} className="input textarea" value={text} onChange={(e) => setText(e.target.value)} required={!file} rows={3} />
        )}
      </Field>
      <div className="composer-file">
        <input
          ref={picker}
          type="file"
          className="visually-hidden"
          tabIndex={-1}
          aria-hidden="true"
          onChange={(e) => {
            setFile(e.target.files?.[0] ?? null)
            e.target.value = ''
          }}
        />
        {file ? (
          <span className="composer-file-chip">
            <span className="composer-file-name">{file.name}</span>
            <span className="muted small">{fileSize(file.size)}</span>
            <button type="button" className="btn btn-ghost btn-small" onClick={() => setFile(null)} aria-label={`Remove ${file.name}`}>
              Remove
            </button>
          </span>
        ) : (
          <>
            <button type="button" className="btn btn-outline btn-small" onClick={() => picker.current?.click()}>
              Attach a file
            </button>
            <span className="muted small">or paste or drop one here</span>
          </>
        )}
      </div>
      <div className="composer-later">
        <label className="check-row">
          <input type="checkbox" checked={later} onChange={(e) => setLater(e.target.checked)} />
          <span>Send later</span>
        </label>
        {later && (
          <Field label="Send at" hint="In this device's time zone, at least 10 seconds from now.">
            {(p) => <input {...p} className="input" type="datetime-local" value={when} onChange={(e) => setWhen(e.target.value)} required />}
          </Field>
        )}
      </div>
      <div className="composer-row">
        <Field label="Priority" className="field-inline">
          {(p) => (
            <select {...p} className="input select" value={priority} onChange={(e) => setPriority(Number(e.target.value))}>
              {PRIORITIES.map((v) => (
                <option key={v} value={v}>
                  {priorityText(v)}
                </option>
              ))}
            </select>
          )}
        </Field>
        <button type="submit" className="btn btn-primary" disabled={compose.isPending || !ready}>
          {compose.isPending ? 'Sending…' : later ? 'Schedule' : 'Send'}
        </button>
      </div>
      <p className="form-status" role="status" aria-live="polite">
        {compose.isError ? (
          <span className="form-error"><ErrorText error={compose.error} /></span>
        ) : scheduledFor ? (
          `Scheduled for ${new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short', hourCycle: 'h23' }).format(new Date(scheduledFor * 1000))}.`
        ) : sent ? (
          'Sent.'
        ) : (
          ''
        )}
      </p>
    </form>
  )
}
