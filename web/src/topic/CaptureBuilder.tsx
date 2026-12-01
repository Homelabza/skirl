// SPDX-License-Identifier: AGPL-3.0-only

import { useCallback, useMemo, useState } from 'react'
import { type Captured, previewCaptured, useCapture, useForgetCapture, useSaveCapturedTemplate, useStartCapture } from '../api/capture.ts'
import { type PreviewInput, useTemplates } from '../api/templates.ts'
import type { Topic } from '../api/types.ts'
import { TemplatePreview } from '../admin/TemplatePreview.tsx'
import { usePreview } from '../admin/usePreview.ts'
import { Field } from '../components/Field.tsx'
import { PRIORITIES, priorityText } from '../lib/priority.ts'
import { useNow } from '../lib/useNow.ts'
import {
  buildParts,
  NO_PICKS,
  type Path,
  pathOf,
  type Picks,
  pathText,
  plainText,
  type Replacing,
  replacing,
  samePath,
  valueAt,
  valuesSeen,
} from './captureTemplate.ts'
import { JsonTree } from './JsonTree.tsx'
import '../styles/capture.css'
import { ErrorText } from '../components/ErrorText.tsx'
import { ReplaceAsk } from '../components/ReplaceAsk.tsx'

type Part = 'title' | 'message' | 'priority' | 'tag' | 'link'

const PARTS: [Part, string][] = [
  ['title', 'Title'],
  ['message', 'Message'],
  ['priority', 'Priority'],
  ['tag', 'Tag'],
  ['link', 'Link'],
]

// 0: no level from the template, so the message has the default, 3.
const LEVELS: [number, string][] = [[0, 'Not set'], ...PRIORITIES.map((p): [number, string] => [p, priorityText(p)])]

const time = (s: number) => new Date(s * 1000).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' })

function parse(c: Captured): unknown {
  try {
    return c.text ? (JSON.parse(c.body) as unknown) : undefined
  } catch {
    return undefined
  }
}

/**
 * "Listen for a real message" under Any webhook (docs/specs/T1b.md,
 * section 2): catch what a tool really sends, click its values to say what
 * each is, see the message as it will arrive, and save it as a template.
 * Its managers only; saving is an admin's.
 */
export default function CaptureBuilder({ topic, admin, onSaved }: { topic: Topic; admin: boolean; onSaved: (name: string) => void }) {
  const capture = useCapture(topic.name)
  const start = useStartCapture(topic.name)
  const forget = useForgetCapture(topic.name)
  const save = useSaveCapturedTemplate(topic.name)
  // The templates there are, so that saving over one asks first (admins only).
  const templates = useTemplates(admin)
  const [ask, setAsk] = useState<Replacing | null>(null)
  const now = useNow(5_000).getTime() / 1000
  const [chosen, setChosen] = useState<number | null>(null)
  const [picks, setPicks] = useState<Picks>(NO_PICKS)
  const [selected, setSelected] = useState<Path | null>(null)
  const [name, setName] = useState('')
  const [savedAs, setSavedAs] = useState('')

  const bodies = useMemo(() => capture.data?.bodies ?? [], [capture.data])
  const current = bodies.find((b) => b.id === chosen) ?? bodies[bodies.length - 1]
  const all = useMemo(() => bodies.map(parse), [bodies])
  // The same object while the body is the same, so the preview is not restarted by every render.
  const data = current ? all[bodies.indexOf(current)] : undefined
  const parts = useMemo(() => buildParts(picks), [picks])
  const listening = (capture.data?.listening_until ?? 0) > now

  // The preview: what the template makes of the body, at once when the
  // body is there, then once picking pauses.
  const input = useMemo(() => (data === undefined ? null : { ...parts, body: data, headers: {}, events_param: '' }), [parts, data])
  const send = useCallback((i: PreviewInput, signal: AbortSignal) => previewCaptured(topic.name, i, signal), [topic.name])
  const preview = usePreview(input, send, 400)

  const use = (part: Part, path: Path) => {
    setPicks((p) => {
      switch (part) {
        case 'title':
          return { ...p, title: path }
        case 'message':
          return p.message.some((m) => samePath(m.path, path)) ? p : { ...p, message: [...p.message, { path, label: '' }] }
        case 'priority': {
          // Each value seen there, at the level the generic template gave it
          // (numbers 1–5 as they are), else the default.
          const levels: Record<string, number> = {}
          for (const v of valuesSeen(all, path)) {
            const n = Number(v)
            const g = bodies.find((b, i) => plainText(valueAt(all[i], path)) === v && samePath(pathOf(b.generic.from.priority), path))
            levels[v] = Number.isInteger(n) && n >= 1 && n <= 5 ? n : g ? Number(g.generic.priority) || 0 : 0
          }
          return { ...p, priority: { path, levels } }
        }
        case 'tag':
          return p.tags.some((t) => samePath(t, path)) ? p : { ...p, tags: [...p.tags, path] }
        case 'link':
          return { ...p, link: path }
      }
    })
    setSelected(null)
  }

  const uses = (path: Path): string[] => {
    const out: string[] = []
    if (samePath(picks.title, path)) out.push('Title')
    picks.message.forEach((m, i) => samePath(m.path, path) && out.push(`Message ${i + 1}`))
    if (samePath(picks.priority?.path, path)) out.push('Priority')
    if (picks.tags.some((t) => samePath(t, path))) out.push('Tag')
    if (samePath(picks.link, path)) out.push('Link')
    return out
  }
  const generic = current?.generic.from

  const saveAs = (n: string) => {
    setAsk(null)
    save.mutate(
      { name: n, parts },
      {
        onSuccess: () => {
          setSavedAs(n)
          setPicks(NO_PICKS)
          onSaved(n)
        },
      },
    )
  }
  /** Saves under a new name at once; over a template there already, only once asked (docs/specs/T3.md, D11). */
  const trySave = async (n: string) => {
    const fresh = await templates.refetch()
    const there = replacing(n, fresh.data ?? templates.data ?? [])
    if (there) setAsk(there)
    else saveAs(n)
  }

  return (
    <section className="capture" aria-labelledby="capture-h">
      <h3 className="capture-title" id="capture-h">
        Listen for a real message
      </h3>
      <p className="muted small">
        Skirl listens for 15 minutes and keeps the webhook bodies this topic receives in that time, so you can build a template by clicking on a real
        message: the {capture.data?.keep ?? 5} most recent, up to {Math.round((capture.data?.max_body ?? 65536) / 1024)} KB each, only the body and its
        content type. Only this topic's managers can see them. They are deleted when a template is saved from them, when you press Forget these, or 24
        hours after they arrived.
      </p>
      <div className="capture-bar">
        {listening ? (
          <span role="status">
            Listening until {time(capture.data?.listening_until ?? 0)}: send something from the tool now. {bodies.length} of {capture.data?.keep ?? 5} caught
            {bodies.length >= (capture.data?.keep ?? 5) ? ': a new one replaces the oldest.' : '.'}
          </span>
        ) : (
          <button type="button" className="btn btn-primary" disabled={start.isPending || capture.isPending} onClick={() => start.mutate()}>
            {bodies.length > 0 ? 'Listen again' : 'Listen for a real message'}
          </button>
        )}
        {(listening || bodies.length > 0) && (
          <button type="button" className="btn btn-outline" disabled={forget.isPending} onClick={() => forget.mutate(undefined, { onSuccess: () => setPicks(NO_PICKS) })}>
            Forget these
          </button>
        )}
        {(start.error ?? forget.error ?? capture.error) && <span className="form-error"><ErrorText error={start.error ?? forget.error ?? capture.error} /></span>}
      </div>
      {bodies.length > 0 && current && (
        <>
          <div className="capture-bodies" role="group" aria-label="Caught">
            {bodies.map((b, i) => (
              <button key={b.id} type="button" className="chip" aria-pressed={b.id === current.id} onClick={() => setChosen(b.id)}>
                {i + 1} · {time(b.received_at)}
              </button>
            ))}
          </div>
          {data === undefined ? (
            <p className="muted">
              This one is not JSON{current.content_type ? ` (${current.content_type})` : ''}: Any webhook sends it as the message itself. A template needs JSON.
            </p>
          ) : (
            <div className="capture-work">
              <div className="capture-tree">
                <p className="muted small">Click a value, then say what it is.</p>
                {selected && (
                  <div className="capture-use" role="group" aria-label={`Use ${pathText(selected)} as`}>
                    <span className="mono small">{pathText(selected)}</span>
                    {PARTS.map(([part, label]) => (
                      <button key={part} type="button" className="btn btn-outline btn-small" onClick={() => use(part, selected)}>
                        {label}
                      </button>
                    ))}
                  </div>
                )}
                <JsonTree
                  value={data}
                  selected={selected}
                  onPick={setSelected}
                  mark={(path) => [
                    ...uses(path),
                    ...(samePath(pathOf(generic?.title), path) && !picks.title ? ['generic: title'] : []),
                    ...(samePath(pathOf(generic?.message), path) && picks.message.length === 0 ? ['generic: message'] : []),
                  ]}
                />
              </div>
              <div className="capture-side">
                <Chosen picks={picks} setPicks={setPicks} seen={all} />
                <section aria-labelledby="capture-preview-h" aria-live="polite">
                  <h4 className="capture-sub" id="capture-preview-h">
                    As it will arrive
                  </h4>
                  <TemplatePreview preview={preview.result} failed={preview.failed} />
                </section>
                {admin ? (
                  <form
                    className="capture-save"
                    onSubmit={(e) => {
                      e.preventDefault()
                      void trySave(name.trim())
                    }}
                  >
                    <Field label="Template name" hint="a-z, 0-9, _ and -. The sender's address above then names it.">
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
                          pattern="(?!new$)[a-z0-9][a-z0-9_\-]{0,63}"
                          spellCheck={false}
                        />
                      )}
                    </Field>
                    <button type="submit" className="btn btn-primary" disabled={save.isPending || templates.isFetching || name.trim() === '' || ask !== null}>
                      Save as template
                    </button>
                  </form>
                ) : (
                  <p className="muted small">Saving a template is for admins: an admin can open this page while what was caught is kept, and save it from here.</p>
                )}
                {ask && <ReplaceAsk ask={ask} pending={save.isPending} onReplace={() => saveAs(ask.name)} onKeep={() => setAsk(null)} />}
                {save.isError && <p className="form-error"><ErrorText error={save.error} /></p>}
              </div>
            </div>
          )}
        </>
      )}
      {savedAs && bodies.length === 0 && (
        <p role="status">
          Saved as <span className="mono">{savedAs}</span>: the address above uses ?template={savedAs}, and what was caught is forgotten.
        </p>
      )}
    </section>
  )
}

/** What was picked for each part, with the labels and levels to set. */
function Chosen({ picks, setPicks, seen }: { picks: Picks; setPicks: (f: (p: Picks) => Picks) => void; seen: unknown[] }) {
  const auto = <span className="muted">as Any webhook works it out</span>
  const remove = (label: string, onClick: () => void) => (
    <button type="button" className="btn btn-ghost btn-small" onClick={onClick} aria-label={`Remove ${label}`}>
      Remove
    </button>
  )
  return (
    <dl className="capture-picks">
      <dt>Title</dt>
      <dd>
        {picks.title ? (
          <span className="capture-line">
            <span className="mono">{pathText(picks.title)}</span>
            {remove('the title', () => setPicks((p) => ({ ...p, title: undefined })))}
          </span>
        ) : (
          auto
        )}
      </dd>
      <dt>Message</dt>
      <dd>
        {picks.message.length === 0
          ? auto
          : picks.message.map((m, i) => (
              <div key={pathText(m.path)} className="capture-line">
                <span className="mono">{pathText(m.path)}</span>
                <input
                  className="input"
                  aria-label={`Label for message line ${i + 1}`}
                  placeholder="Label (optional)"
                  value={m.label}
                  onChange={(e) => setPicks((p) => ({ ...p, message: p.message.map((x, j) => (j === i ? { ...x, label: e.target.value } : x)) }))}
                />
                {remove(`message line ${i + 1}`, () => setPicks((p) => ({ ...p, message: p.message.filter((_, j) => j !== i) })))}
              </div>
            ))}
      </dd>
      <dt>Priority</dt>
      <dd>
        {picks.priority ? (
          <>
            <span className="capture-line">
              <span className="mono">{pathText(picks.priority.path)}</span>
              {remove('the priority', () => setPicks((p) => ({ ...p, priority: undefined })))}
            </span>
            <div className="capture-levels">
              {valuesSeen(seen, picks.priority.path).map((v) => (
                <label key={v} className="capture-level">
                  <span className="mono">{v}</span>
                  <select
                    className="input select"
                    value={picks.priority?.levels[v] ?? 0}
                    onChange={(e) => setPicks((p) => (p.priority ? { ...p, priority: { ...p.priority, levels: { ...p.priority.levels, [v]: Number(e.target.value) } } } : p))}
                  >
                    {LEVELS.map(([n, l]) => (
                      <option key={n} value={n}>
                        {l}
                      </option>
                    ))}
                  </select>
                </label>
              ))}
            </div>
          </>
        ) : (
          auto
        )}
      </dd>
      <dt>Tags</dt>
      <dd>
        {picks.tags.length === 0
          ? auto
          : picks.tags.map((t, i) => (
              <span key={pathText(t)} className="capture-line">
                <span className="mono">{pathText(t)}</span>
                {remove(`tag ${i + 1}`, () => setPicks((p) => ({ ...p, tags: p.tags.filter((_, j) => j !== i) })))}
              </span>
            ))}
      </dd>
      <dt>Link</dt>
      <dd>
        {picks.link ? (
          <span className="capture-line">
            <span className="mono">{pathText(picks.link)}</span>
            {remove('the link', () => setPicks((p) => ({ ...p, link: undefined })))}
          </span>
        ) : (
          auto
        )}
      </dd>
    </dl>
  )
}
