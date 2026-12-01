// SPDX-License-Identifier: AGPL-3.0-only

import { formatDuration, HOUR_MS, wholeUnits } from '../lib/duration.ts'
import { unsaved } from '../lib/unsaved.ts'
import { useSynced } from '../lib/useSynced.ts'
import { type FormEvent, useState } from 'react'
import { useSaveConsoleSettings } from '../api/manage.ts'
import type { ConsoleSettings, MessageSettings } from '../api/types.ts'
import { Field } from '../components/Field.tsx'
import { LeaveGuard } from '../components/LeaveGuard.tsx'
import { ErrorText } from '../components/ErrorText.tsx'

const MB = 1024 * 1024

/**
 * A number of whole hours from 1 to max, as typed ("168", or "7 days"),
 * and the hint that says it as people write it ("7 days. …").
 */
function hours(text: string, max: number, hint: string): { n: number | null; hint: string } {
  const n = wholeUnits(text, HOUR_MS)
  const ok = n !== null && n >= 1 && n <= max
  return { n: ok ? n : null, hint: ok ? `${formatDuration(n * HOUR_MS)}. ${hint}` : hint }
}

type Draft = Record<'file' | 'total' | 'visitor' | 'daily' | 'expiry', string>

function draftOf(m: MessageSettings): Draft {
  return {
    file: String(m.file_size_limit / MB),
    total: String(m.total_size_limit / MB / 1024),
    visitor: String(m.visitor_size_limit / MB),
    daily: String(m.visitor_daily_download / MB),
    expiry: String(m.attachment_expiry_hours),
  }
}

/** Admin → Settings → Attachments (docs/specs/M6b.md, section 1). */
export function AttachmentsForm({ s }: { s: ConsoleSettings }) {
  const save = useSaveConsoleSettings()
  const [d, setD] = useSynced<Draft>(draftOf(s.messages))
  const [saved, setSaved] = useState(false)
  const num = (v: string) => Number(v)
  const expiry = hours(d.expiry, 87600, 'In hours, or a time such as 7 days. Never longer than the topic keeps the message.')
  const sizes = [d.file, d.total, d.visitor, d.daily]
  const valid = sizes.every((v) => Number.isFinite(num(v)) && num(v) > 0) && expiry.n !== null
  const next: MessageSettings = {
    ...s.messages,
    file_size_limit: Math.round(num(d.file) * MB),
    total_size_limit: Math.round(num(d.total) * 1024 * MB),
    visitor_size_limit: Math.round(num(d.visitor) * MB),
    visitor_daily_download: Math.round(num(d.daily) * MB),
    attachment_expiry_hours: expiry.n ?? 0,
  }
  const dirty = unsaved(next, s.messages)
  const submit = (e: FormEvent) => {
    e.preventDefault()
    setSaved(false)
    save.mutate({ messages: next }, { onSuccess: () => setSaved(true) })
  }
  const field = (key: keyof Draft, label: string, hint: string, unit: string) => (
    <Field label={label} hint={hint}>
      {(p) => (
        <span className="input-unit">
          <input {...p} className="input" inputMode="decimal" value={d[key]} onChange={(e) => setD({ ...d, [key]: e.target.value })} required />
          <span className="muted small">{unit}</span>
        </span>
      )}
    </Field>
  )
  return (
    <form className="form settings-fields" onSubmit={submit}>
      <LeaveGuard dirty={dirty} />
      <p className="muted">Files sent with messages, kept in the data directory. Changes apply at once.</p>
      {field('file', 'Largest file', 'Bigger uploads are refused.', 'MB')}
      {field('visitor', 'Files per sender', 'What one person, or one address when signed out, may keep at a time.', 'MB')}
      {field('total', 'All files on the server', 'When it is full, uploads wait for old files to expire.', 'GB')}
      {field('daily', 'Downloads per reader per day', 'Per address, signed in or not, counted from midnight UTC.', 'MB')}
      {field('expiry', 'Keep files for', expiry.hint, 'hours')}
      <p className="form-status" role="status" aria-live="polite">
        {save.isError ? <span className="form-error"><ErrorText error={save.error} /></span> : saved ? 'Saved. In force now.' : ''}
      </p>
      <div>
        <button type="submit" className="btn btn-primary" disabled={save.isPending || !valid || !dirty}>
          Save
        </button>
      </div>
    </form>
  )
}

/** Admin → Settings → Scheduled delivery (docs/specs/M6b.md, section 2). */
export function DelayForm({ s }: { s: ConsoleSettings }) {
  const save = useSaveConsoleSettings()
  const [text, setText] = useSynced(String(s.messages.max_delay_hours))
  const [saved, setSaved] = useState(false)
  const delay = hours(text, 720, 'In hours, or a time such as 3 days; 1 hour to 30 days.')
  const valid = delay.n !== null
  const next = { ...s.messages, max_delay_hours: delay.n ?? 0 }
  const dirty = unsaved(next, s.messages)
  const submit = (e: FormEvent) => {
    e.preventDefault()
    setSaved(false)
    save.mutate({ messages: next }, { onSuccess: () => setSaved(true) })
  }
  return (
    <form className="form settings-fields" onSubmit={submit}>
      <LeaveGuard dirty={dirty} />
      <p className="muted">How far ahead a message may be sent for later. ntfy allows 3 days (72 hours).</p>
      <Field label="Longest delay" hint={delay.hint}>
        {(p) => (
          <span className="input-unit">
            <input {...p} className="input" inputMode="numeric" value={text} onChange={(e) => setText(e.target.value)} required aria-invalid={!valid} />
            <span className="muted small">hours</span>
          </span>
        )}
      </Field>
      <p className="form-status" role="status" aria-live="polite">
        {save.isError ? <span className="form-error"><ErrorText error={save.error} /></span> : saved ? 'Saved. In force now.' : ''}
      </p>
      <div>
        <button type="submit" className="btn btn-primary" disabled={save.isPending || !valid || !dirty}>
          Save
        </button>
      </div>
    </form>
  )
}

/** Admin → Settings → Pictures from other sites (docs/specs/M6b.md, section 8). */
export function ImagesForm({ s }: { s: ConsoleSettings }) {
  const save = useSaveConsoleSettings()
  const [on, setOn] = useSynced(s.messages.load_external_images)
  const [saved, setSaved] = useState(false)
  const dirty = on !== s.messages.load_external_images
  const submit = (e: FormEvent) => {
    e.preventDefault()
    setSaved(false)
    save.mutate({ messages: { ...s.messages, load_external_images: on } }, { onSuccess: () => setSaved(true) })
  }
  return (
    <form className="form settings-fields" onSubmit={submit}>
      <LeaveGuard dirty={dirty} />
      <p className="muted">When on, readers&rsquo; browsers contact whatever address a publisher names, to show its icons and pictures (HTTPS only; Skirl itself never fetches them).</p>
      <label className="check-row">
        <input
          type="checkbox"
          checked={on}
          onChange={(e) => {
            setSaved(false)
            setOn(e.target.checked)
          }}
        />
        <span>Load pictures from other sites</span>
      </label>
      <p className="form-status" role="status" aria-live="polite">
        {save.isError ? <span className="form-error"><ErrorText error={save.error} /></span> : saved ? 'Saved. Pages show it from their next load.' : ''}
      </p>
      <div>
        <button type="submit" className="btn btn-primary" disabled={save.isPending || !dirty}>
          Save
        </button>
      </div>
    </form>
  )
}
