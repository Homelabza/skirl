// SPDX-License-Identifier: AGPL-3.0-only

import { type FormEvent, useId, useMemo, useRef, useState } from 'react'
import { partsOf, previewTemplate, type TemplateParts, useDeleteTemplate, useSaveTemplate, useTemplates } from '../api/templates.ts'
import { AutoTextarea } from '../components/AutoTextarea.tsx'
import { Field } from '../components/Field.tsx'
import type { Replacing } from '../topic/captureTemplate.ts'
import { TemplateHelp } from './TemplateHelp.tsx'
import { askBeforeSaving, namePattern, reservedText } from './templateNames.ts'
import { type Sample, SAMPLES } from './templateSamples.ts'
import { TemplatePreview } from './TemplatePreview.tsx'
import { usePreview } from './usePreview.ts'
import { ErrorText } from '../components/ErrorText.tsx'
import { ReplaceAsk } from '../components/ReplaceAsk.tsx'
import { unsaved } from '../lib/unsaved.ts'

type TextPart = 'title' | 'message' | 'priority' | 'tags' | 'click' | 'sequence_id' | 'event'

const PARTS: { key: TextPart; label: string; hint: string; rows: number }[] = [
  { key: 'title', label: 'Title', hint: 'ntfy’s part. Empty: none.', rows: 4 },
  { key: 'message', label: 'Message', hint: 'ntfy’s part. Rendered against the JSON body; empty is “triggered”.', rows: 8 },
  { key: 'priority', label: 'Priority', hint: 'ntfy’s part: 1–5 or min, low, default, high, urgent. Empty: the request’s.', rows: 4 },
  { key: 'tags', label: 'Tags', hint: 'Comma-separated; emoji short codes show as emoji.', rows: 4 },
  // Usually one line each: two to start with, growing with what is typed.
  { key: 'click', label: 'Link', hint: 'Opened when the message is clicked.', rows: 2 },
  { key: 'sequence_id', label: 'Sequence id', hint: 'A later message with the same id replaces this one.', rows: 2 },
  { key: 'event', label: 'Event', hint: 'Rendered first: the id of what happened, or empty to drop it.', rows: 2 },
]

const asText = (v: unknown) => JSON.stringify(v, null, 2)

/** A template's parts as they read: an empty part is no part, whichever the server or the editor wrote. */
const asRead = (p: TemplateParts) => Object.fromEntries(Object.entries(p).map(([k, v]) => [k, v === '' ? null : v]))

function parseHeaders(text: string): Record<string, string> {
  const out: Record<string, string> = {}
  for (const line of text.split('\n')) {
    const i = line.indexOf(':')
    if (i > 0) out[line.slice(0, i).trim()] = line.slice(i + 1).trim()
  }
  return out
}

const headerText = (h: Record<string, string>) =>
  Object.entries(h)
    .map(([k, v]) => `${k}: ${v}`)
    .join('\n')

export type Draft = { name: string; parts: TemplateParts; sample: Sample; isNew: boolean; builtin: boolean }

/**
 * The editor: every part in the main column; beside it (below it on a
 * narrower window) how templates work, a sample and a live preview
 * (docs/specs/T1a-ui.md, section 2). savedBefore: the page was just made
 * by saving a new template, so it says so.
 */
export function TemplateEditor({
  draft,
  onSaved,
  onDeleted,
  readOnly,
  savedBefore = false,
}: {
  draft: Draft
  onSaved: (name: string) => void
  onDeleted: () => void
  readOnly: boolean
  savedBefore?: boolean
}) {
  const [name, setName] = useState(draft.name)
  const [parts, setParts] = useState<TemplateParts>(partsOf(draft.parts))
  const [body, setBody] = useState(asText(draft.sample.body))
  const [headers, setHeaders] = useState(headerText(draft.sample.headers))
  const [events, setEvents] = useState('')
  const [confirm, setConfirm] = useState(false)
  const [savedNote, setSavedNote] = useState(savedBefore)
  // Saving over a template there already asks first (docs/specs/T4.md, item 3).
  const [ask, setAsk] = useState<Replacing | null>(null)
  const templates = useTemplates()
  const existing = templates.data ?? []
  // Names a template cannot have, refused here as the server refuses them
  // (tmpl.ValidName): new, the address of this page, and auto and forgejo.
  const reserved = reservedText(name.trim(), existing)
  const taken = reserved !== null
  const save = useSaveTemplate()
  const del = useDeleteTemplate()
  // Against the template as the page opened it: for a new one, nothing
  // saved and no name; for a built-in being customised, the built-in.
  const dirty = name.trim() !== draft.name || unsaved(asRead(parts), asRead(partsOf(draft.parts)))
  const id = useId()
  // The part last edited and where its cursor was, for "Insert" (TemplateHelp).
  const last = useRef<{ key: TextPart; el: HTMLTextAreaElement } | null>(null)
  const [example, setExample] = useState('')

  const sample = useMemo((): { ok: true; value: unknown } | { ok: false } => {
    try {
      return { ok: true, value: JSON.parse(body) as unknown }
    } catch {
      return { ok: false }
    }
  }, [body])
  // The preview: at once when the page opens, then once typing pauses.
  const input = useMemo(() => (sample.ok ? { ...parts, body: sample.value, headers: parseHeaders(headers), events_param: events } : null), [parts, sample, headers, events])
  const { result: preview, failed } = usePreview(input, previewTemplate, 700)

  const set = (key: TextPart, v: string) => setParts((p) => ({ ...p, [key]: v === '' && key !== 'message' ? null : v }))
  const setAction = (i: number, k: 'label' | 'url', v: string) => setParts((p) => ({ ...p, actions: p.actions.map((a, j) => (j === i ? { ...a, [k]: v } : a)) }))
  const setEvent = (i: number, change: Partial<TemplateParts['events'][number]>) =>
    setParts((p) => ({ ...p, events: p.events.map((e, j) => (j === i ? { ...e, ...change } : e)) }))
  /** Puts a function's name at the cursor: bare inside {{ }}, else in {{ }} of its own. */
  const insert = (fn: string) => {
    const at = last.current ?? { key: 'message' as const, el: null }
    const value = parts[at.key] ?? ''
    const pos = at.el?.selectionStart ?? value.length
    const before = value.slice(0, pos)
    const inside = before.lastIndexOf('{{') > before.lastIndexOf('}}')
    const text = inside ? `${before.endsWith(' ') || before.endsWith('(') ? '' : ' '}${fn} ` : `{{ ${fn} }}`
    set(at.key, before + text + value.slice(pos))
    const caret = pos + text.length
    requestAnimationFrame(() => {
      const el = last.current?.el
      if (!el) return
      el.focus()
      el.setSelectionRange(caret, caret)
    })
  }
  const takeExample = (name: string) => {
    setExample(name)
    const sample = SAMPLES[name]
    if (!sample) return
    setBody(asText(sample.body))
    setHeaders(headerText(sample.headers))
  }
  const saveAs = (n: string) => {
    setAsk(null)
    save.mutate({ name: n, parts }, { onSuccess: () => onSaved(n) })
  }
  /** A template saved here, under its own name, saves at once; a new one over a template there already, only once asked. */
  const submit = (e: FormEvent) => {
    e.preventDefault()
    setSavedNote(false)
    const n = name.trim()
    if (!draft.isNew) {
      saveAs(n)
      return
    }
    void templates.refetch().then((fresh) => {
      const there = askBeforeSaving(n, draft, fresh.data ?? existing)
      if (there) setAsk(there)
      else saveAs(n)
    })
  }

  return (
    <form className="tpl-editor" onSubmit={submit} aria-label={`Template ${draft.name || 'new'}`}>
      <div className="tpl-parts">
        {draft.isNew && (
          <Field label="Name" hint={reserved ?? 'a-z, 0-9, _ and -. A name in use asks before replacing that template.'}>
            {(p) => (
              <input
                {...p}
                className="input mono"
                value={name}
                onChange={(e) => {
                  setName(e.target.value)
                  setAsk(null)
                }}
                required
                pattern={namePattern(existing)}
                aria-invalid={taken}
                spellCheck={false}
              />
            )}
          </Field>
        )}
        {PARTS.map((p) => (
          <Field key={p.key} label={p.label} hint={p.hint}>
            {(fp) => (
              <AutoTextarea
                {...fp}
                className="input mono tpl-text"
                rows={p.rows}
                value={parts[p.key] ?? ''}
                readOnly={readOnly}
                spellCheck={false}
                onFocus={(e) => (last.current = { key: p.key, el: e.currentTarget })}
                onChange={(e) => set(p.key, e.target.value)}
              />
            )}
          </Field>
        ))}
        <fieldset className="tpl-rows">
          <legend className="field-label">Buttons (up to 3)</legend>
          {parts.actions.map((a, i) => (
            <div key={i} className="tpl-row">
              <input className="input tpl-row-first" aria-label={`Button ${i + 1} label`} value={a.label} readOnly={readOnly} onChange={(e) => setAction(i, 'label', e.target.value)} />
              <input className="input mono tpl-row-second" aria-label={`Button ${i + 1} URL`} value={a.url} readOnly={readOnly} spellCheck={false} onChange={(e) => setAction(i, 'url', e.target.value)} />
              {!readOnly && (
                <span className="tpl-row-end">
                  <button type="button" className="btn btn-ghost btn-small" onClick={() => setParts((p) => ({ ...p, actions: p.actions.filter((_, j) => j !== i) }))}>
                    Remove
                  </button>
                </span>
              )}
            </div>
          ))}
          {parts.actions.length === 0 && readOnly && <p className="muted small">None.</p>}
          {!readOnly && parts.actions.length < 3 && (
            <button type="button" className="btn btn-outline btn-small" onClick={() => setParts((p) => ({ ...p, actions: [...p.actions, { label: '', url: '' }] }))}>
              Add a button
            </button>
          )}
        </fieldset>
        <fieldset className="tpl-rows">
          <legend className="field-label">Events a sender can choose</legend>
          {parts.events.map((ev, i) => (
            <div key={i} className="tpl-row">
              <input className="input mono tpl-row-first" aria-label={`Event ${i + 1} id`} value={ev.id} readOnly={readOnly} spellCheck={false} onChange={(e) => setEvent(i, { id: e.target.value })} />
              <input className="input tpl-row-second" aria-label={`Event ${i + 1} label`} value={ev.label} readOnly={readOnly} onChange={(e) => setEvent(i, { label: e.target.value })} />
              <span className="tpl-row-end">
                <label className="check-row">
                  <input type="checkbox" checked={ev.default} disabled={readOnly} onChange={(e) => setEvent(i, { default: e.target.checked })} />
                  <span>On at first</span>
                </label>
                {!readOnly && (
                  <button type="button" className="btn btn-ghost btn-small" onClick={() => setParts((p) => ({ ...p, events: p.events.filter((_, j) => j !== i) }))}>
                    Remove
                  </button>
                )}
              </span>
            </div>
          ))}
          {parts.events.length === 0 && readOnly && <p className="muted small">None.</p>}
          {!readOnly && (
            <button type="button" className="btn btn-outline btn-small" onClick={() => setParts((p) => ({ ...p, events: [...p.events, { id: '', label: '', default: true }] }))}>
              Add an event
            </button>
          )}
        </fieldset>
        <Field label="Reply" hint="What the sender gets back.">
          {(p) => (
            <select {...p} className="input select" value={parts.reply} disabled={readOnly} onChange={(e) => setParts((x) => ({ ...x, reply: e.target.value as TemplateParts['reply'] }))}>
              <option value="">The message (JSON)</option>
              <option value="ok">The text “ok” (Slack-style senders)</option>
              <option value="empty">Nothing, 204 (Discord-style senders)</option>
            </select>
          )}
        </Field>
        {!readOnly && ask && <ReplaceAsk ask={ask} pending={save.isPending} onReplace={() => saveAs(ask.name)} onKeep={() => setAsk(null)} />}
        {!readOnly && (
          <div className="tpl-actions">
            <p className="form-status" role="status" aria-live="polite">
              {save.isError ? <span className="form-error"><ErrorText error={save.error} /></span> : save.isSuccess || savedNote ? 'Saved. In force now.' : ''}
            </p>
            <button type="submit" className="btn btn-primary" disabled={save.isPending || name.trim() === '' || taken || ask !== null || !dirty}>
              Save
            </button>
            {!draft.isNew &&
              (confirm ? (
                <>
                  <button type="button" className="btn btn-danger" disabled={del.isPending} onClick={() => del.mutate(draft.name, { onSuccess: onDeleted })}>
                    {draft.builtin ? 'Delete, bring the built-in back' : 'Delete for good'}
                  </button>
                  {/* The way back, as every destructive question has (the RC1 last pass, item 9). */}
                  <button type="button" className="btn btn-ghost" onClick={() => (setConfirm(false), del.reset())}>
                    Cancel
                  </button>
                </>
              ) : (
                <button type="button" className="btn btn-outline" onClick={() => setConfirm(true)}>
                  Delete
                </button>
              ))}
          </div>
        )}
      </div>
      <div className="tpl-side">
        <TemplateHelp onInsert={readOnly ? undefined : insert} />
        <section className="tpl-side-part" aria-labelledby={`${id}-sample`}>
          <h2 className="section-title" id={`${id}-sample`}>
            Sample
          </h2>
          <Field label="Start from an example" hint="A real message from a tool Skirl has a template for. Or paste one your tool sent.">
            {(p) => (
              <select {...p} className="input select" value={example} onChange={(e) => takeExample(e.target.value)}>
                <option value="">Choose a tool…</option>
                {Object.keys(SAMPLES).map((name) => (
                  <option key={name} value={name}>
                    {name}
                  </option>
                ))}
              </select>
            )}
          </Field>
          <Field label="JSON body">{(p) => <AutoTextarea {...p} className="input mono tpl-text" rows={12} value={body} spellCheck={false} onChange={(e) => setBody(e.target.value)} />}</Field>
          <Field label="Headers" hint="One per line, Name: value.">
            {(p) => <AutoTextarea {...p} className="input mono tpl-text" value={headers} spellCheck={false} onChange={(e) => setHeaders(e.target.value)} />}
          </Field>
          <Field
            label={
              <>
                <span className="literal">?events=</span> in the sender’s URL
              </>
            }
            hint="Empty: the defaults."
          >
            {(p) => <input {...p} className="input mono" value={events} spellCheck={false} onChange={(e) => setEvents(e.target.value)} />}
          </Field>
        </section>
        <section className="tpl-side-part" aria-labelledby={`${id}-preview`} aria-live="polite">
          <h2 className="section-title" id={`${id}-preview`}>
            Preview
          </h2>
          <TemplatePreview preview={sample.ok ? preview : null} failed={sample.ok ? failed : 'The sample is not JSON.'} />
        </section>
      </div>
    </form>
  )
}
