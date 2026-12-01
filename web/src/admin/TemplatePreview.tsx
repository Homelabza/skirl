// SPDX-License-Identifier: AGPL-3.0-only

import { LearnMore } from '../components/LearnMore.tsx'
import { explainError, whereText } from './templateErrors.ts'
import type { Preview } from '../api/templates.ts'
import { PrioritySquare } from '../components/PrioritySquare.tsx'
import { emojiText } from '../lib/emojiText.ts'
import { linkProps, safeUrl } from '../lib/links.ts'
import { priorityText } from '../lib/priority.ts'

/**
 * A preview of what a template makes, as the inbox shows it: the
 * priority, the emoji from the tags, the title and text, the other tags
 * and the buttons. Or that the publish is dropped, or the error. Before
 * the first answer (usePreview asks at once), that it is on its way.
 */
export function TemplatePreview({ preview, failed }: { preview: Preview | null; failed: string | null }) {
  if (failed) return <p className="form-error">{failed}</p>
  if (!preview) return <p className="muted">Rendering…</p>
  if (preview.error) {
    // Which part and line, then the reason (docs/help/templates.md, "Three common mistakes").
    const x = explainError(preview.error)
    return (
      <div className="tpl-preview-error" role="alert">
        <p className="form-error">
          {whereText(x)}: {x.reason}
        </p>
        <p className="muted small">
          Error {preview.error.code}. <LearnMore page="templates" heading="three-common-mistakes" />
        </p>
      </div>
    )
  }
  if (preview.dropped) {
    return (
      <p className="tpl-skipped">
        Skipped{preview.event ? <> (event <span className="mono">{preview.event}</span>)</> : ''}: the sender gets a normal answer; nothing is stored or sent.
      </p>
    )
  }
  const codes = new Set(preview.emoji.map((e) => e.tag))
  const labels = preview.tags.filter((t) => !codes.has(t))
  const chars = emojiText(preview.emoji.map((e) => e.char).join(' '))
  const click = safeUrl(preview.click)
  return (
    <div className="tpl-card">
      <PrioritySquare priority={preview.priority || 3} />
      <div className="tpl-card-body">
        <p className="tpl-card-title">
          {chars && <span className="row-emoji">{chars} </span>}
          {preview.title || preview.message.split('\n')[0]}
        </p>
        {preview.title && <p className="tpl-card-text">{preview.message}</p>}
        {labels.length > 0 && (
          <ul className="tags" aria-label="Tags">
            {labels.map((t, i) => (
              <li key={i} className="tag">
                {t}
              </li>
            ))}
          </ul>
        )}
        {(click || preview.actions.length > 0) && (
          <div className="row-actions">
            {click && (
              <a className="btn btn-primary btn-small" {...linkProps(click)}>
                Open link
              </a>
            )}
            {preview.actions.map((a, i) => (
              <a key={i} className="btn btn-outline btn-small" {...linkProps(a.url)}>
                {a.label}
              </a>
            ))}
          </div>
        )}
        <dl className="tpl-meta">
          {preview.event && (
            <>
              <dt>Event</dt>
              <dd className="mono">{preview.event}</dd>
            </>
          )}
          <dt>Priority</dt>
          <dd>{priorityText(preview.priority || 3)}</dd>
          {preview.sequence_id && (
            <>
              <dt>Sequence</dt>
              <dd className="mono">{preview.sequence_id}</dd>
            </>
          )}
        </dl>
      </div>
    </div>
  )
}
