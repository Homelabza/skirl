// SPDX-License-Identifier: AGPL-3.0-only

import { useQueryClient } from '@tanstack/react-query'
import { lazy, Suspense, useEffect, useId, useRef, useState } from 'react'
import { useLocation, useNavigate } from 'react-router'
import { ingestRead, useMarkRead } from '../api/queries.ts'
import type { Action, Message } from '../api/types.ts'
import { copy } from '../lib/clipboard.ts'
import { linkProps, safeUrl } from '../lib/links.ts'
import { actionNote } from '../lib/actions.ts'
import { httpActions, runAction } from '../push/run.ts'
import type { Note } from './ActionAsk.tsx'

// A message's buttons (docs/specs/M6b.md, section 5): view opens, copy
// copies, http is run by this browser through the service worker (never by
// the server), broadcast is for ntfy's Android app. What each did, or why
// it cannot, is said next to the buttons.
//
// An http button's address is the sender's choice, so before its request
// leaves the reader sees its method and address and agrees (SEC2, XSS2):
// once, or always for this topic and that address on this device
// (ActionAsk.tsx, a chunk of its own). The worker checks it again and sends
// nothing otherwise. A notification's button that is not allowed yet opens
// the message here as /m/{id}?action={action id} (routes/MessageLink.tsx),
// and it asks.
const HttpAction = lazy(() => import('./ActionAsk.tsx'))

/** The action a link asked about, when it is this message's (routes/MessageLink.tsx). */
function linkedAction(state: unknown, id: string): string {
  const s = state as { message?: { id?: unknown }; action?: unknown } | null
  return s?.message?.id === id && typeof s.action === 'string' ? s.action : ''
}

export function MessageActions({ message: m, click, onOpen }: { message: Message; click: string | null; onOpen: () => void }) {
  const base = useId()
  const [notes, setNotes] = useState<Record<number, Note>>({})
  /** The http button being run or asked about; n tells one press from the next. */
  const [active, setActive] = useState<{ i: number; pressed: boolean; n: number } | null>(null)
  const markRead = useMarkRead()
  const qc = useQueryClient()
  const location = useLocation()
  const navigate = useNavigate()
  const handled = useRef(false)
  const actions = m.actions ?? []
  const askFor = linkedAction(location.state, m.id)

  const note = (i: number, n: Note | null) => setNotes((all) => ({ ...Object.fromEntries(Object.entries(all).filter(([k]) => Number(k) !== i)), ...(n ? { [i]: n } : {}) }))
  const cleared = (a: Action) => {
    if (a.clear && !m.read) markRead.mutate({ message: m, read: true })
  }
  const start = (i: number, pressed: boolean) => setActive((p) => ({ i, pressed, n: (p?.n ?? 0) + 1 }))

  // Arrived from a notification's button (or a link) for one of these
  // actions: ask about it once, and take it out of this page's history
  // entry so that opening the message again does not ask again. Never
  // sent from here without the reader's press, allowed or not.
  useEffect(() => {
    if (!askFor || handled.current || httpActions() !== 'ok') return
    const i = actions.findIndex((a) => a.id === askFor && a.action === 'http')
    if (i < 0) return
    handled.current = true
    navigate(location.pathname + location.search, { replace: true, state: { ...(location.state as object), action: undefined } })
    queueMicrotask(() => start(i, false))
    // eslint-disable-next-line react-hooks/exhaustive-deps -- once, for the action the link named
  }, [askFor])

  if (actions.length === 0 && !click) return null

  const press = async (a: Action, i: number) => {
    if (a.action === 'copy' && a.value) {
      const ok = await copy(a.value)
      note(i, ok ? { text: 'Copied' } : { text: 'This browser did not allow copying', error: true })
      if (ok) cleared(a)
      return
    }
    if (a.action === 'http' && a.id) start(i, true)
  }

  const run = active && actions[active.i]
  const lines = actions
    .map((a, i) => ({ i, label: a.label, n: notes[i] ?? (actionNote(a, httpActions()) ? { text: actionNote(a, httpActions()) ?? '' } : null) }))
    .filter((l) => l.n !== null)
  return (
    <>
      <div className="row-actions">
        {click && (
          <a className="btn btn-primary" {...linkProps(click)} onClick={onOpen}>
            Open link
          </a>
        )}
        {actions.map((a, i) => {
          const cls = `btn ${!click && i === 0 ? 'btn-primary' : 'btn-outline'}`
          const fixed = actionNote(a, httpActions())
          const described = notes[i] || fixed ? `${base}-${i}` : undefined
          const href = a.action === 'view' ? safeUrl(a.url) : null
          if (href) {
            return (
              <a key={a.id ?? i} className={cls} {...linkProps(href)} onClick={() => cleared(a)}>
                {a.label}
              </a>
            )
          }
          return (
            <button
              key={a.id ?? i}
              type="button"
              className={fixed ? 'btn btn-outline' : cls}
              disabled={fixed !== null || active?.i === i}
              aria-describedby={described}
              onClick={() => void press(a, i)}
            >
              {a.label}
            </button>
          )
        })}
      </div>
      {active && run && (
        <Suspense fallback={null}>
          <HttpAction
            key={active.n}
            message={m.id}
            action={run}
            pressed={active.pressed}
            run={runAction}
            onNote={(n) => note(active.i, n)}
            onCleared={() => ingestRead(qc, { id: m.id, read: true })}
            onEnd={() => setActive((p) => (p?.n === active.n ? null : p))}
          />
        </Suspense>
      )}
      {lines.length > 0 && (
        <ul className="action-notes" aria-live="polite">
          {lines.map(({ i, label, n }) => (
            <li key={i} id={`${base}-${i}`} className={n?.error ? 'action-note is-error' : 'action-note'}>
              <span className="action-note-label">{label}:</span> {n?.text}
            </li>
          ))}
        </ul>
      )}
    </>
  )
}
