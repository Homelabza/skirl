// SPDX-License-Identifier: AGPL-3.0-only

import { useEffect, useRef, useState } from 'react'
import { ApiError } from '../api/client.ts'
import type { Preview, PreviewInput } from '../api/templates.ts'
import { errorText } from '../lib/errors.ts'

/** What a template preview shows: the server's result, or why there is none. */
export type PreviewState = { result: Preview | null; failed: string | null }

/** Asks the server what a template makes of a sample (Admin → Templates, or a topic's Listen for a real message). */
export type SendPreview = (input: PreviewInput, signal: AbortSignal) => Promise<Preview>

/**
 * Asks for input's preview: at once when now is true (nothing shown yet:
 * the page has just opened), else once changes pause for wait ms (the
 * server allows 30 a minute). Calls done with the result or the reason;
 * returns what cancels it.
 */
export function startPreview(send: SendPreview, input: PreviewInput, now: boolean, wait: number, done: (r: { result: Preview } | { failed: string }) => void): () => void {
  const ctl = new AbortController()
  const run = () => {
    send(input, ctl.signal).then(
      (result) => done({ result }),
      (err: unknown) => {
        if (ctl.signal.aborted) return
        done({ failed: err instanceof ApiError && err.status === 429 ? 'Preview paused for a moment (too many in a minute).' : errorText(err) })
      },
    )
  }
  if (now) {
    run()
    return () => ctl.abort()
  }
  const t = setTimeout(run, wait)
  return () => {
    clearTimeout(t)
    ctl.abort()
  }
}

/**
 * A template preview that shows its result when the page opens, and
 * follows changes once they pause (the RC1 review, item 3: it said "Change
 * the template or the sample to see the result." until something changed).
 * input null: nothing to preview. input and send must keep their identity
 * while they mean the same (useMemo, useCallback).
 */
export function usePreview(input: PreviewInput | null, send: SendPreview, wait: number): PreviewState {
  const [state, setState] = useState<PreviewState>({ result: null, failed: null })
  // Whether a result or a failure was shown; until then a preview is asked
  // for at once. A request cancelled before its answer (a change, or React
  // running the effect twice in development) leaves it unshown.
  const shown = useRef(false)
  useEffect(() => {
    if (!input) return
    return startPreview(send, input, !shown.current, wait, (r) => {
      shown.current = true
      if ('result' in r) setState({ result: r.result, failed: null })
      else setState((s) => ({ ...s, failed: r.failed }))
    })
  }, [input, send, wait])
  return state
}
