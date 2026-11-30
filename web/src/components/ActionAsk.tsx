// SPDX-License-Identifier: AGPL-3.0-only

import { useEffect, useId, useRef, useState } from 'react'
import type { Action } from '../api/types.ts'
import type { Ask, Confirm, runAction } from '../push/run.ts'
import { LearnMore } from './LearnMore.tsx'
import '../styles/action-ask.css'

// An http action button pressed, or named by /m/{id}?action= (SEC2, XSS2):
// what it would send is asked of the service worker, and nothing leaves
// before the reader agreed, here, to its method and address (or allowed
// them before, for a press). Its own chunk, with its styles, loaded the
// first time a button is used: most visits never need it (the first
// load's budget, e2e/firstload.spec.ts). MessageActions shows the notes.

/** What a button did, or why not, next to the buttons. */
export type Note = { text: string; error?: boolean }

type Props = {
  message: string
  action: Action
  /** Pressed: sent at once when allowed. Otherwise (a link) it always asks. */
  pressed: boolean
  run: typeof runAction
  onNote: (n: Note | null) => void
  onCleared: () => void
  /** Done: sent, failed or cancelled. */
  onEnd: () => void
}

export default function HttpAction({ message, action, pressed, run, onNote, onCleared, onEnd }: Props) {
  const [asking, setAsking] = useState<{ ask: Ask; changed: boolean } | null>(null)
  const started = useRef(false)
  const id = action.id ?? ''

  /** Runs it: with what the reader confirmed, or relying on an allowance. */
  const send = async (confirm?: Confirm) => {
    setAsking(null)
    onNote({ text: 'Sending…' })
    const r = await run(message, id, confirm ? { confirm } : {})
    if (!r.ok && r.reason === 'ask') {
      // Not allowed (any more), or it changed since the reader agreed.
      onNote(null)
      setAsking({ ask: r.ask, changed: !!confirm })
      return
    }
    if (r.ok) {
      onNote({ text: 'Done' })
      // The worker marked it read; the stream says so too.
      if (r.cleared) onCleared()
    } else {
      onNote({ text: r.text, error: true })
    }
    onEnd()
  }

  // Once: what would it send, and is that allowed already? Nothing is sent.
  useEffect(() => {
    if (started.current) return
    started.current = true
    void (async () => {
      const r = await run(message, id, { check: true })
      if (r.ok) return onEnd()
      if (r.reason !== 'ask') {
        onNote({ text: r.text, error: true })
        return onEnd()
      }
      if (r.allowed && pressed) return send()
      setAsking({ ask: r.ask, changed: false })
    })()
    // eslint-disable-next-line react-hooks/exhaustive-deps -- once per press
  }, [])

  if (!asking) return null
  const { ask } = asking
  return (
    <Question
      key={`${ask.method} ${ask.origin} ${asking.changed}`}
      ask={ask}
      changed={asking.changed}
      onSend={(remember) => void send({ method: ask.method, origin: ask.origin, remember })}
      onCancel={() => {
        onNote({ text: 'Not sent' })
        onEnd()
      }}
    />
  )
}

/**
 * What it sends and where, Send request and Cancel, and "Always allow"
 * for the message's topic and that address on this device. In the page,
 * not a browser dialog. Escape cancels.
 */
function Question({ ask, changed, onSend, onCancel }: { ask: Ask; changed: boolean; onSend: (remember: boolean) => void; onCancel: () => void }) {
  const id = useId()
  const [always, setAlways] = useState(false)
  const box = useRef<HTMLDivElement>(null)
  // Keyboard and screen reader users land on the question, not on Send.
  useEffect(() => box.current?.focus(), [])
  return (
    <div
      className="action-ask"
      role="group"
      aria-labelledby={`${id}-q`}
      aria-describedby={`${id}-why`}
      tabIndex={-1}
      ref={box}
      onKeyDown={(e) => {
        if (e.key === 'Escape') onCancel()
      }}
    >
      <p className="action-ask-q" id={`${id}-q`}>
        {changed && 'This button changed since you agreed. '}
        {/* bdi: a label with right-to-left marks cannot reorder the rest of the sentence. */}
        <strong>
          <bdi>{ask.label}</bdi>
        </strong>{' '}
        sends a <span className="mono">{ask.method}</span> request to <span className="mono action-ask-origin">{ask.origin}</span>.
      </p>
      <p className="action-ask-why muted" id={`${id}-why`}>
        Whoever sent this message chose that address. It can be a device on your own network, and it acts on the request even when this browser cannot show its answer. Send it only if you expect this button to call there.{' '}
        <LearnMore page="message-features" heading="http" />
      </p>
      <label className="action-ask-always">
        <input type="checkbox" checked={always} onChange={(e) => setAlways(e.target.checked)} />
        <span>
          Always allow for <span className="mono">{ask.topic}</span> and <span className="mono">{ask.host}</span> on this device
        </span>
      </label>
      <div className="action-ask-bar">
        <button type="button" className="btn btn-primary" onClick={() => onSend(always)}>
          Send request
        </button>
        <button type="button" className="btn btn-outline" onClick={onCancel}>
          Cancel
        </button>
      </div>
    </div>
  )
}
