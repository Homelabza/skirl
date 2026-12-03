// SPDX-License-Identifier: AGPL-3.0-only

import { unsaved } from '../lib/unsaved.ts'
import { useSynced } from '../lib/useSynced.ts'
import { type FormEvent, useState } from 'react'
import { type QuietHours, useQuietHours, useSaveQuietHours } from '../api/quiet.ts'
import { PRIORITIES, priorityText } from '../lib/priority.ts'
import { Field } from './Field.tsx'
import { LeaveGuard } from './LeaveGuard.tsx'
import { ErrorText } from './ErrorText.tsx'
import { QueryError } from './QueryError.tsx'

// Settings → Notifications → Quiet hours (docs/specs/M6b.md, section 7).

/** This browser's time zone, the default for a user who has none yet. */
function browserZone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone
  } catch {
    return 'UTC'
  }
}

function zones(): string[] {
  try {
    return Intl.supportedValuesOf('timeZone')
  } catch {
    return []
  }
}

/** Monday first; 0 is Sunday, as the server counts. */
const WEEK = [1, 2, 3, 4, 5, 6, 0]

function dayName(d: number, style: 'long' | 'short'): string {
  // 2026-11-29 was a Sunday.
  return new Intl.DateTimeFormat(undefined, { weekday: style, timeZone: 'UTC' }).format(new Date(Date.UTC(2026, 10, 29 + d)))
}

/** ownPage: on Settings → Quiet hours, whose title already says it. */
export function QuietHoursSection({ ownPage = false }: { ownPage?: boolean }) {
  const q = useQuietHours()
  return (
    <section className="settings-section" aria-labelledby="quiet-h">
      <h2 className={ownPage ? 'visually-hidden' : 'section-title'} id="quiet-h">
        Quiet hours
      </h2>
      <p className="muted">No notifications on your devices at these times, except from the priority you choose. Messages still arrive in your inbox; nothing is sent later.</p>
      {q.isPending ? (
        <p className="muted">Loading…</p>
      ) : q.data === undefined ? (
        <p className="form-error"><ErrorText error={q.error} /></p>
      ) : (
        // A refresh that failed keeps the form, with a line above it.
        <>
          <QueryError query={q} />
          <QuietForm saved={q.data} />
        </>
      )}
    </section>
  )
}

function QuietForm({ saved }: { saved: QuietHours }) {
  const save = useSaveQuietHours()
  const base = { ...saved, timezone: saved.timezone || browserZone() }
  const [form, setForm] = useSynced<QuietHours>(base)
  const [done, setDone] = useState(false)
  const set = (change: Partial<QuietHours>) => {
    setDone(false)
    setForm((f) => ({ ...f, ...change }))
  }
  const toggleDay = (d: number) => set({ days: form.days.includes(d) ? form.days.filter((x) => x !== d) : [...form.days, d].sort() })
  const valid = !form.enabled || (form.days.length > 0 && form.timezone.trim() !== '' && form.from !== '' && form.to !== '')
  const next = { ...form, timezone: form.timezone.trim() }
  const dirty = unsaved(next, base)
  const submit = (e: FormEvent) => {
    e.preventDefault()
    save.mutate(next, { onSuccess: () => setDone(true) })
  }
  return (
    <form className="form quiet-form" onSubmit={submit}>
      <LeaveGuard dirty={dirty} />
      <label className="check-row">
        <input type="checkbox" checked={form.enabled} onChange={(e) => set({ enabled: e.target.checked })} />
        <span>Quiet hours on</span>
      </label>
      <div className="quiet-times">
        <Field label="From">{(p) => <input {...p} className="input" type="time" value={form.from} onChange={(e) => set({ from: e.target.value })} required />}</Field>
        <Field label="To">{(p) => <input {...p} className="input" type="time" value={form.to} onChange={(e) => set({ to: e.target.value })} required />}</Field>
      </div>
      <fieldset className="quiet-days">
        <legend className="field-label">Days</legend>
        <div className="quiet-day-list">
          {WEEK.map((d) => (
            <label key={d} className="quiet-day">
              <input type="checkbox" checked={form.days.includes(d)} onChange={() => toggleDay(d)} aria-label={dayName(d, 'long')} />
              <span aria-hidden="true">{dayName(d, 'short')}</span>
            </label>
          ))}
        </div>
        <span className="field-hint">The days quiet hours begin: Friday 22:00 to 07:00 covers Saturday morning. From and to the same time is the whole day.</span>
      </fieldset>
      <Field label="Time zone" hint="Taken from this browser; change it if your devices live elsewhere.">
        {(p) => (
          <>
            <input {...p} className="input" list="quiet-zones" value={form.timezone} onChange={(e) => set({ timezone: e.target.value })} required={form.enabled} spellCheck={false} />
            <datalist id="quiet-zones">
              {zones().map((z) => (
                <option key={z} value={z} />
              ))}
            </datalist>
          </>
        )}
      </Field>
      <Field label="Still notify me from priority">
        {(p) => (
          <select {...p} className="input select" value={form.min_priority} onChange={(e) => set({ min_priority: Number(e.target.value) })}>
            {PRIORITIES.map((v) => (
              <option key={v} value={v}>
                {priorityText(v)}
              </option>
            ))}
          </select>
        )}
      </Field>
      <p className="form-status" role="status" aria-live="polite">
        {save.isError ? <span className="form-error"><ErrorText error={save.error} /></span> : done ? 'Saved.' : ''}
      </p>
      <div>
        <button type="submit" className="btn btn-primary" disabled={save.isPending || !valid || !dirty}>
          Save
        </button>
      </div>
    </form>
  )
}
