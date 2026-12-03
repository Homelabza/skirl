// SPDX-License-Identifier: AGPL-3.0-only

// A repeats group's own list and its read state (RC7; docs/specs/RC7.md,
// section 1, "In the app"): GET /messages/{id}/group, newest first, paged
// with before; POST /messages/{id}/group/read and /group/unread, for every
// stored message of the group. The stream keeps the list current
// (queries.ts ingestMessage, ingestRead, ingestDelete).

import { type QueryClient, useInfiniteQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { api } from './client.ts'
import { groupKey, repeated } from './groups.ts'
import { ingestRead, refetchLists } from './queries.ts'
import type { Message, MessagePage } from './types.ts'

/** The messages of m's group, newest first, a page at a time (the inbox's page). */
export function groupQuery(m: Message, enabled = true) {
  const seq = m.group?.seq ?? 0
  return {
    queryKey: groupKey(seq),
    queryFn: ({ pageParam, signal }: { pageParam: string; signal: AbortSignal }) => {
      const p = new URLSearchParams()
      if (pageParam) p.set('before', pageParam)
      p.set('limit', '50')
      return api<MessagePage>(`/messages/${encodeURIComponent(m.id)}/group?${p}`, { signal })
    },
    initialPageParam: '',
    getNextPageParam: (last: MessagePage) => last.next || undefined,
    enabled: enabled && seq > 0,
  }
}

export function useGroup(m: Message, enabled = true) {
  return useInfiniteQuery(groupQuery(m, enabled))
}

type GroupRead = { message: Message; read: boolean }

/** The mutation of useMarkGroupRead (also for its test). */
export function markGroupRead(qc: QueryClient) {
  return {
    mutationFn: ({ message, read }: GroupRead) => api<void>(`/messages/${encodeURIComponent(message.id)}/group/${read ? 'read' : 'unread'}`, { method: 'POST' }),
    onMutate: ({ message, read }: GroupRead) => {
      if (message.group) ingestRead(qc, { group: message.group.seq, read })
    },
    onError: () => refetchLists(qc),
  }
}

/** Every message of m's group read (opening the group), or unread. */
export function useMarkGroupRead() {
  return useMutation(markGroupRead(useQueryClient()))
}

/**
 * What opening a row marks read (RC7): a group's row, the whole group (its
 * newest may be read while an older one is not); one message, itself, if
 * it is unread.
 */
export function readOnOpen(m: Message, oneMessage: boolean): 'group' | 'message' | null {
  if (!oneMessage && repeated(m)) return 'group'
  return m.read ? null : 'message'
}
