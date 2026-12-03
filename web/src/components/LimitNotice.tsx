// SPDX-License-Identifier: AGPL-3.0-only

import { useQueryClient } from '@tanstack/react-query'
import { useSyncExternalStore } from 'react'
import { limitNow, watchLimit } from '../api/client.ts'
import { SPACING } from '../api/spacing.ts'
import { waitText } from '../lib/errors.ts'
import { LearnMore } from './LearnMore.tsx'

/** The line itself; waiting: something on the page has not loaded yet. */
export function LimitLine({ waiting }: { waiting: boolean }) {
  const limit = useSyncExternalStore(watchLimit, limitNow, limitNow)
  if (!limit.short && !limit.closed) return null
  const wait = waitText(limit.seconds)
  let text = `The server was limiting requests a moment ago, so for a minute this page updates every ${SPACING.short / 1000} seconds.`
  if (limit.closed) {
    text = waiting
      ? `The server is limiting requests for a moment. This page loads by itself in ${wait}.`
      : `Not up to date: the server is limiting requests for a moment. This page catches up by itself in ${wait}.`
  }
  return (
    <p className="limit-notice" role="status">
      {text} <LearnMore page="rate-limits" heading="when-skirls-pages-meet-the-limit" />
    </p>
  )
}

/**
 * docs/specs/RC6.md, section 2, item 3: while the person's request
 * allowance is used up, every page keeps what it shows and says so in one
 * quiet line at its top, with when it catches up; a page still loading
 * says it loads by itself. Nothing is refused to them: their requests wait
 * and go first (api/client.ts).
 */
export function LimitNotice() {
  const qc = useQueryClient()
  const waiting = qc
    .getQueryCache()
    .findAll({ type: 'active' })
    .some((q) => q.state.data === undefined && q.state.fetchStatus !== 'idle')
  return <LimitLine waiting={waiting} />
}
