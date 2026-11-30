// SPDX-License-Identifier: AGPL-3.0-only

import { useEffect, useState } from 'react'
import { Field } from '../components/Field.tsx'
import { LearnMore } from '../components/LearnMore.tsx'
import { readFlag, setFlag } from '../lib/flags.ts'
import { type Fn, findFunctions, parseReference } from './templateFunctions.ts'

// Beside the template editor's parts (docs/specs/T1a.md, section 7): the
// short version of docs/help/templates.md, and a search over the function
// reference, docs/help/template-functions.md (made from the code), that
// puts the chosen function where the cursor is.

/** Folded away on this browser (docs/specs/T1a-ui.md, section 2). */
const FOLDED = 'skirl.template-help-folded'

/**
 * onInsert puts a function's name in the part last edited; absent when the
 * template is read only. It can be folded away, and stays as it was left.
 */
export function TemplateHelp({ onInsert }: { onInsert?: (name: string) => void }) {
  const [open, setOpen] = useState(() => !readFlag(FOLDED))
  const [fns, setFns] = useState<Fn[] | null>(null)
  const [query, setQuery] = useState('')
  useEffect(() => {
    let live = true
    void import('../../../docs/help/template-functions.md?raw').then(
      (m: { default: string }) => live && setFns(parseReference(m.default)),
      () => live && setFns([]),
    )
    return () => {
      live = false
    }
  }, [])
  const found = fns ? findFunctions(fns, query) : []
  return (
    <details className="tpl-help" open={open} onToggle={(e) => setOpen(e.currentTarget.open)}>
      <summary
        className="tpl-help-summary"
        onClick={(e) => {
          // The click decides, and is remembered; the toggle event follows.
          e.preventDefault()
          setOpen(!open)
          setFlag(FOLDED, open)
        }}
      >
        <h2 className="section-title" id="tpl-help-h">
          How templates work
        </h2>
        <span className="muted small tpl-help-fold">{open ? 'Fold away' : 'Show'}</span>
      </summary>
      <ul className="tpl-help-list">
        <li>
          Text between <code>{'{{'}</code> and <code>{'}}'}</code> is filled in from the sample's JSON: <code>{'{{ .monitor.name }}'}</code> reads a
          field, and dots go deeper.
        </li>
        <li>
          <code>{'{{ .note | default "none" }}'}</code> gives a fallback; <code>{'{{ if .up }}up{{ else }}down{{ end }}'}</code> picks a text.
        </li>
        <li>
          For a part that only some messages have, use <code>dig</code> or <code>with</code>: reading into something missing stops the template.
        </li>
        <li>The preview shows the message as you type. Save when it looks right: it is in force at once.</li>
      </ul>
      <p className="muted small">
        The whole guide, with a worked example. <LearnMore page="templates" />
      </p>
      <p className="muted small">
        Every function, with an example of each. <LearnMore page="template-functions" />
      </p>
      <Field label="Find a function" hint={onInsert ? 'By name or by what it does. Insert puts it where the cursor was.' : 'By name or by what it does.'}>
        {(p) => <input {...p} className="input" type="search" value={query} onChange={(e) => setQuery(e.target.value)} autoComplete="off" spellCheck={false} />}
      </Field>
      {query.trim() !== '' && fns && found.length === 0 && <p className="muted small">No function by that name. Try what it does: "date", "list", "replace".</p>}
      {found.length > 0 && (
        <ul className="tpl-fns" aria-label="Functions found">
          {found.map((f) => (
            <li key={f.name} className="tpl-fn">
              <div className="tpl-fn-head">
                <span className="mono tpl-fn-name">{f.name}</span>
                <span className="muted small">{f.group}</span>
                {onInsert && (
                  <button type="button" className="btn btn-outline btn-small" onClick={() => onInsert(f.name)} aria-label={`Insert ${f.name}`}>
                    Insert
                  </button>
                )}
              </div>
              <p className="small">{f.what}</p>
              {f.example && <code className="tpl-fn-example">{f.example}</code>}
            </li>
          ))}
        </ul>
      )}
    </details>
  )
}
