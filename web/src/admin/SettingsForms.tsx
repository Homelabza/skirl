// SPDX-License-Identifier: AGPL-3.0-only

import { type FormEvent, useState } from 'react'
import { useSaveConsoleSettings } from '../api/manage.ts'
import type { ConsoleSettings, Visibility } from '../api/types.ts'
import { Field } from '../components/Field.tsx'
import { LeaveGuard } from '../components/LeaveGuard.tsx'
import { DURATION_EXAMPLE, parseDuration } from '../lib/duration.ts'
import { VISIBILITY } from '../lib/topics.ts'
import { unsaved } from '../lib/unsaved.ts'
import { useSynced } from '../lib/useSynced.ts'
import { fixedAt } from '../setup/fixedAt.ts'
import { GroupingFields } from '../topic/GroupingFields.tsx'
import { groupingOf, groupingValues, quietOk, VISIBILITY_MEANS } from '../topic/topicLib.ts'
import { ErrorText } from '../components/ErrorText.tsx'

/** Admin → Settings → New topics and people. */
export function DefaultsForm({ s }: { s: ConsoleSettings }) {
  const save = useSaveConsoleSettings()
  const [days, setDays] = useSynced(String(s.defaults.retention_days))
  const [visibility, setVisibility] = useSynced<Visibility>(s.defaults.visibility)
  const [canCreate, setCanCreate] = useSynced(s.defaults.can_create_topics)
  // The grouping new topics get (RC7), where the server has it.
  const kept = s.defaults.grouping
  const [grouping, setGrouping] = useSynced(kept ? groupingValues(kept) : null)
  const [saved, setSaved] = useState(false)
  const n = Number(days)
  const ok = Number.isInteger(n) && n >= 1 && n <= 3650 && (!grouping || quietOk(grouping.quiet))
  const next = { retention_days: n, visibility, can_create_topics: canCreate, grouping: grouping && kept ? groupingOf(grouping, kept) : undefined }
  const dirty = unsaved(next, s.defaults)
  const submit = (e: FormEvent) => {
    e.preventDefault()
    setSaved(false)
    save.mutate({ defaults: next }, { onSuccess: () => setSaved(true) })
  }
  return (
    <form className="form settings-fields" onSubmit={submit}>
      <LeaveGuard dirty={dirty} />
      {/* The unit beside the field, as on every settings page, never in the label. */}
      <Field label="Keep messages" hint="For topics made from now on. 1 to 3650.">
        {(p) => (
          <span className="input-unit">
            <input {...p} className="input" type="number" min={1} max={3650} value={days} onChange={(e) => setDays(e.target.value)} required aria-invalid={!ok} />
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
      {grouping && <GroupingFields value={grouping} onChange={setGrouping} applies="For topics made from now on." />}
      <label className="check-row">
        <input type="checkbox" checked={canCreate} onChange={(e) => setCanCreate(e.target.checked)} />
        <span>New people may create topics</span>
      </label>
      <p className="form-status" role="status" aria-live="polite">
        {save.isError ? <span className="form-error"><ErrorText error={save.error} /></span> : saved ? 'Saved. Applies from now on.' : ''}
      </p>
      <div>
        <button type="submit" className="btn btn-primary" disabled={save.isPending || !ok || !dirty}>
          Save
        </button>
      </div>
    </form>
  )
}

/** One rate limit; time: a length of time ("1 minute"), which the server shows and takes as people write it. */
type Limit = { key: string; label: string; hint: string; time?: true }

/**
 * The rate-limit settings (internal/ratelimit/settings.go), as people read
 * them, under the sub-headings of docs/specs/T1a-ui.md, section 1. kept:
 * still in force when --no-rate-limit turned the rest off.
 */
const LIMITS: { title: string; kept?: true; limits: Limit[] }[] = [
  {
    title: 'Signed out',
    limits: [
      { key: 'ratelimit.anonymous.request_burst', label: 'Requests in a burst, signed out', hint: 'Per address. 0: no limit.' },
      { key: 'ratelimit.anonymous.request_replenish', label: 'One more request every, signed out', hint: 'A time, such as 5 seconds, 500 ms or 10 minutes.', time: true },
      { key: 'ratelimit.anonymous.subscriptions', label: 'Open subscriptions, signed out', hint: 'Per address.' },
    ],
  },
  {
    title: 'Signed in',
    limits: [
      { key: 'ratelimit.authenticated.request_burst', label: 'Requests in a burst, signed in', hint: "Per person, twice: once for Skirl's pages reading, once for everything else. 0: no limit." },
      { key: 'ratelimit.authenticated.request_replenish', label: 'One more request every, signed in', hint: 'A time, such as 500 ms.', time: true },
      { key: 'ratelimit.authenticated.subscriptions', label: 'Open subscriptions, signed in', hint: 'Per person.' },
    ],
  },
  {
    title: 'New topics',
    limits: [
      { key: 'ratelimit.authenticated.topic_creation_burst', label: 'New topics in a burst', hint: 'Per person.' },
      { key: 'ratelimit.authenticated.topic_creation_replenish', label: 'One more new topic every', hint: 'A time, such as 1 minute.', time: true },
    ],
  },
  {
    title: 'Sign-in attempts',
    kept: true,
    limits: [
      { key: 'ratelimit.failed_logins.limit', label: 'Failed sign-ins before a pause', hint: 'Bad tokens per address; wrong passwords per address and user name. 0: no limit.' },
      { key: 'ratelimit.failed_logins.window', label: 'Failed sign-ins counted over', hint: 'A time, such as 10 minutes.', time: true },
    ],
  },
  {
    title: 'Without limits',
    limits: [{ key: 'ratelimit.exempt', label: 'Addresses without limits', hint: 'Addresses or CIDRs, comma separated. Empty: none.' }],
  },
]

/** Admin → Settings → Rate limits; read-only when they were turned off at start. */
export function LimitsForm({ s }: { s: ConsoleSettings }) {
  return s.rate_limits.locked ? <FixedLimits s={s} /> : <EditLimits s={s} />
}

function EditLimits({ s }: { s: ConsoleSettings }) {
  const save = useSaveConsoleSettings()
  const [values, setValues] = useSynced<Record<string, string>>(s.rate_limits.values)
  const [saved, setSaved] = useState(false)
  const changed = Object.fromEntries(Object.entries(values).filter(([k, v]) => v !== s.rate_limits.values[k]))
  const unread = (l: Limit) => l.time === true && parseDuration(values[l.key] ?? '') === null
  const ok = LIMITS.every((g) => g.limits.every((l) => !unread(l)))
  const submit = (e: FormEvent) => {
    e.preventDefault()
    setSaved(false)
    save.mutate({ rate_limits: changed }, { onSuccess: () => setSaved(true) })
  }
  return (
    <form className="form settings-fields" onSubmit={submit}>
      <LeaveGuard dirty={Object.keys(changed).length > 0} />
      <p className="muted">Changes apply at once. Open subscriptions stay open and count against the new limits.</p>
      <fieldset className="settings-fieldset">
        <legend className="visually-hidden">Limits</legend>
        {LIMITS.map((g) => (
          <fieldset key={g.title} className="settings-group">
            <legend className="settings-group-title">{g.title}</legend>
            {g.limits.map((l) => (
              <Field key={l.key} label={l.label} hint={l.hint} error={unread(l) ? `Write ${DURATION_EXAMPLE}.` : null}>
                {(p) => (
                  <input
                    {...p}
                    className={l.key === 'ratelimit.exempt' ? 'input mono' : 'input'}
                    value={values[l.key] ?? ''}
                    onChange={(e) => setValues({ ...values, [l.key]: e.target.value })}
                    aria-invalid={unread(l)}
                    autoComplete="off"
                    spellCheck={false}
                  />
                )}
              </Field>
            ))}
          </fieldset>
        ))}
      </fieldset>
      <p className="form-status" role="status" aria-live="polite">
        {save.isError ? <span className="form-error"><ErrorText error={save.error} /></span> : saved ? 'Saved. In force now.' : ''}
      </p>
      <div>
        <button type="submit" className="btn btn-primary" disabled={save.isPending || !ok || Object.keys(changed).length === 0}>
          Save
        </button>
      </div>
    </form>
  )
}

/** A limit's value as the fixed page shows it: 0 is no limit, an empty list none. */
function shown(l: Limit, v: string | undefined): string {
  if (v === undefined || v.trim() === '') return 'None'
  if (v === '0' || (l.time && parseDuration(v) === 0)) return 'No limit'
  return v
}

/**
 * Rate limits turned off when Skirl was started (--no-rate-limit or
 * SKIRL_NO_RATE_LIMIT): what is saved, as text, with no field and no Save,
 * and where to change it (docs/help/admin-settings.md, "Settings fixed
 * when Skirl was started").
 */
function FixedLimits({ s }: { s: ConsoleSettings }) {
  const v = s.rate_limits.values
  return (
    <div className="settings-fields fixed-settings">
      <div className="note" role="note">
        <p>
          <strong>Rate limits are off.</strong> They were turned off when Skirl was started, so nothing limits requests, subscriptions or new topics. Failed
          sign-ins are still limited.
        </p>
        <p>{fixedAt({ value: true, locked: true, by: s.rate_limits.by })}</p>
        <p className="muted">Started without it, Skirl applies the numbers below again, and they can be changed here.</p>
      </div>
      {LIMITS.map((g) => (
        <section key={g.title} className="settings-group">
          <h2 className="settings-group-title">
            {g.title} <span className="muted small">{g.kept ? '· in force' : '· off now'}</span>
          </h2>
          <dl className="fixed-values">
            {g.limits.map((l) => (
              <div key={l.key}>
                <dt className="field-label">{l.label}</dt>
                <dd className={l.key === 'ratelimit.exempt' && v[l.key] ? 'mono' : undefined}>{shown(l, v[l.key])}</dd>
              </div>
            ))}
          </dl>
        </section>
      ))}
    </div>
  )
}
