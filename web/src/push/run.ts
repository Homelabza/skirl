// SPDX-License-Identifier: AGPL-3.0-only

// Asks the service worker to run a message's http action (src/sw/actions.ts;
// docs/specs/M6b.md, section 5). The page's own policy never lets it call
// another address; the worker's does. The worker sends nothing the reader
// has not agreed to (SEC2, XSS2): a check says what a button would send
// and whether it is allowed already; a run carries what the reader
// confirmed, or relies on an allowance.

import type { HttpAvailability } from '../lib/actions.ts'
// Types only: the worker's code must stay out of the app's chunks.
import type { Confirm, RunRequest, RunResult } from '../sw/actions.ts'
import { askBuild, PAGE_BUILD } from './worker.ts'

export type { Ask, Asked, Confirm, RunResult } from '../sw/actions.ts'

/** Longer than the worker's own wait for the target (15 s). */
const ANSWER_MS = 20_000

/** Whether http actions can run here, or the reason they cannot. */
export function httpActions(): HttpAvailability {
  if (!window.isSecureContext) return 'needs-https'
  if (!('serviceWorker' in navigator) || !import.meta.env.PROD) return 'unsupported'
  return 'ok'
}

export async function runAction(message: string, action: string, opts: { check?: boolean; confirm?: Confirm } = {}): Promise<RunResult> {
  const worker = await Promise.race([
    navigator.serviceWorker.ready.then((r) => r.active),
    new Promise<null>((resolve) => setTimeout(() => resolve(null), 5000)),
  ])
  if (!worker) return { ok: false, reason: 'network', text: 'The service worker is not running; reload the page.' }
  // Only this page's own build of the worker runs a button: one from
  // before SEC2 ran every request it was handed, "check" ones too
  // (it takes over by itself in a moment: push/worker.ts).
  if (PAGE_BUILD && (await askBuild(worker)) !== PAGE_BUILD) {
    return { ok: false, reason: 'network', text: 'Skirl is updating here. Try again in a moment.' }
  }
  const ch = new MessageChannel()
  return new Promise((resolve) => {
    const late = setTimeout(() => resolve({ ok: false, reason: 'timeout', text: 'No answer from the service worker.' }), ANSWER_MS)
    ch.port1.onmessage = (e: MessageEvent<RunResult>) => {
      clearTimeout(late)
      resolve(e.data)
    }
    const req: RunRequest = { type: 'skirl-run', message, action, ...(opts.check ? { check: true } : {}), ...(opts.confirm ? { confirm: opts.confirm } : {}) }
    worker.postMessage(req, [ch.port2])
  })
}
