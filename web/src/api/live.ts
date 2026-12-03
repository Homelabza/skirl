// SPDX-License-Identifier: AGPL-3.0-only

// Pages update by themselves (docs/specs/T1a.md, section 3). The server's
// "changed" events say what changed, never the data (internal/api/live.go
// lists them); each refetches the lists that show it, those on screen
// spaced (spacing.ts) and the others when next shown.

import type { QueryClient, QueryKey } from '@tanstack/react-query'
import { refetchSpaced, type Shown } from './spacing.ts'

export type { Shown } from './spacing.ts'

/**
 * What a change touches: the query keys (prefixes) to refetch. The server
 * checks' answer (['admin', 'diagnostics']) works out the checks on
 * Skirl's own data at each answer, so it is refetched with the device list
 * and the deliveries it counts: Diagnostics' cards, Overview's line and the
 * Admin count change with the lists (internal/diagnostics/current.go).
 */
export const AFFECTS: Record<string, QueryKey[]> = {
  people: [['admin', 'people'], ['access'], ['admin', 'overview'], ['admin', 'devices'], ['admin', 'tokens'], ['admin', 'diagnostics']],
  tokens: [['tokens'], ['admin', 'tokens']],
  devices: [['devices'], ['admin', 'devices'], ['admin', 'overview'], ['admin', 'diagnostics']],
  deliveries: [['deliveries'], ['delivery'], ['devices'], ['admin', 'log'], ['admin', 'recent'], ['admin', 'devices'], ['admin', 'overview'], ['admin', 'diagnostics']],
  topics: [['topics'], ['topic'], ['admin', 'topics'], ['admin', 'overview']],
  access: [['access'], ['topic']],
  scheduled: [['scheduled']],
  messages: [['admin', 'overview'], ['admin', 'topics'], ['admin', 'log'], ['admin', 'recent'], ['admin', 'diagnostics']],
  templates: [['admin', 'templates'], ['templates']],
  settings: [['admin', 'settings'], ['setup'], ['admin', 'diagnostics']],
  quiet: [['quiet-hours']],
  diagnostics: [['admin', 'diagnostics']],
  capture: [['capture']],
  sessions: [['sessions'], ['admin', 'sessions']],
}

export type Change = { what: string; topic?: string }

/** Refetches what a change touches, spaced. */
export function applyChange(qc: QueryClient, c: Change) {
  for (const key of AFFECTS[c.what] ?? []) {
    // A topic's own lists: only that topic's.
    const k = c.topic && (key[0] === 'access' || key[0] === 'scheduled' || key[0] === 'capture') ? [...key, c.topic.toLowerCase()] : key
    refetchSpaced(qc, { queryKey: k }, 'change')
  }
}

/** While the stream is down, everything on screen is fetched this often. */
export const POLL_EVERY = 30_000
/** A tab hidden longer than this refetches when shown again. */
export const HIDDEN_FOR = 60_000

/**
 * The fallback while the stream is down: every POLL_EVERY, refetch what
 * is on screen (spaced: several tabs each poll). Returns a stop function;
 * call start again to restart.
 */
export function pollWhileDown(qc: QueryClient): { start: () => void; stop: () => void } {
  let timer: ReturnType<typeof setInterval> | undefined
  return {
    start: () => {
      if (timer !== undefined) return
      timer = setInterval(() => refetchSpaced(qc, { type: 'active' }), POLL_EVERY)
    },
    stop: () => {
      clearInterval(timer)
      timer = undefined
    },
  }
}

/**
 * Refetch what is on screen when the tab is shown again after HIDDEN_FOR:
 * a hidden tab's stream may have been held back, and its pages are old.
 * Returns the remove function.
 */
export function refetchAfterHidden(qc: QueryClient, now = () => Date.now(), doc: Shown = document): () => void {
  let hiddenAt = doc.visibilityState === 'hidden' ? now() : 0
  const onChange = () => {
    if (doc.visibilityState === 'hidden') {
      hiddenAt = now()
      return
    }
    if (hiddenAt && now() - hiddenAt > HIDDEN_FOR) refetchSpaced(qc, { type: 'active' })
    hiddenAt = 0
  }
  doc.addEventListener('visibilitychange', onChange)
  return () => doc.removeEventListener('visibilitychange', onChange)
}
