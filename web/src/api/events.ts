// SPDX-License-Identifier: AGPL-3.0-only

// The live connection: one EventSource on /api/v1/events per tab. New
// messages and read changes update the caches directly; a "topics" event
// (the topic set changed) refetches and reconnects, because a stream's
// topics are fixed when it opens. The server replays nothing, so every
// hello refetches: after a reconnect every list, on the first the messages
// and counts, since the page may have fetched them before the stream was
// there and a message published in between would reach neither (seen in
// CI: e2e/flows.spec.ts, two browsers).
//
// Every other page updates through "changed" events (live.ts). While the
// stream is down, what is on screen is fetched every 30 s instead, until
// it is back; a tab shown again after a minute hidden refetches. All of
// those refetches are spaced (spacing.ts): a burst of messages must not
// use up the person's request allowance (docs/specs/RC6.md). The messages
// themselves are applied one by one as they arrive, never spaced.

import { type QueryClient, useQueryClient } from '@tanstack/react-query'
import { useEffect } from 'react'
import { api, whenOpen } from './client.ts'
import { applyChange, type Change, pollWhileDown, refetchAfterHidden, type Shown } from './live.ts'
import { ingestDelete, ingestMessage, ingestRead, refetchIfStale, refetchLists, refetchMessages } from './queries.ts'
import { spacing } from './spacing.ts'
import type { Message, ReadEvent, SequenceEvent, User } from './types.ts'

function parse<T>(e: MessageEvent<string>): T | null {
  try {
    return JSON.parse(e.data) as T
  } catch {
    return null
  }
}

export function useEventStream(enabled: boolean) {
  const qc = useQueryClient()
  useEffect(() => {
    if (!enabled) return
    return openStream(qc)
  }, [enabled, qc])
}

/** What a stream needs of the browser; the burst model (api/burst.test.ts) gives its own. */
export type StreamEnv = { open: (url: string) => EventSource; doc: Shown }

/** Opens the tab's stream and keeps it open; returns the function that closes it. */
export function openStream(qc: QueryClient, env: StreamEnv = { open: (url) => new EventSource(url), doc: document }): () => void {
  let es: EventSource | null = null
  let hellos = 0
  let stopped = false
  let retry: ReturnType<typeof setTimeout> | undefined
  let backoff = 1000
  spacing(qc, env.doc)
  const poll = pollWhileDown(qc)
  const stopHidden = refetchAfterHidden(qc, undefined, env.doc)

  const connect = () => {
    if (stopped) return
    es?.close()
    es = env.open('/api/v1/events')
    es.addEventListener('hello', () => {
      backoff = 1000
      poll.stop()
      if (hellos++ > 0) refetchLists(qc)
      else refetchMessages(qc)
    })
    es.addEventListener('changed', (e) => {
      const c = parse<Change>(e)
      if (c) applyChange(qc, c)
    })
    es.addEventListener('message', (e) => {
      const m = parse<Message>(e)
      if (!m) return
      ingestMessage(qc, m)
      refetchIfStale(qc)
    })
    // A clear comes as read events; a delete drops the sequence.
    es.addEventListener('message_delete', (e) => {
      const ev = parse<SequenceEvent>(e)
      if (!ev) return
      ingestDelete(qc, ev)
    })
    es.addEventListener('read', (e) => {
      const ev = parse<ReadEvent>(e)
      if (!ev) return
      ingestRead(qc, ev)
      refetchIfStale(qc)
    })
    es.addEventListener('topics', () => {
      refetchLists(qc)
      whenOpen(connect)
    })
    es.onerror = () => {
      // Down until the next hello: poll meanwhile.
      if (!stopped) poll.start()
      // CONNECTING: the browser reconnects by itself (the stream ended,
      // say at a keepalive re-check). CLOSED: the server refused the
      // stream; find out whether the session is gone (the client then
      // goes to /login), else try again later.
      if (!es || es.readyState !== es.CLOSED || stopped) return
      es.close()
      void api<User>('/auth/me').then(
        () => schedule(),
        () => schedule(),
      )
    }
  }
  const schedule = () => {
    if (stopped) return
    clearTimeout(retry)
    // Its request counts like any other: not while the gate is closed (client.ts).
    retry = setTimeout(() => whenOpen(connect), backoff)
    backoff = Math.min(backoff * 2, 30_000)
  }

  whenOpen(connect)
  return () => {
    stopped = true
    clearTimeout(retry)
    poll.stop()
    stopHidden()
    es?.close()
  }
}
