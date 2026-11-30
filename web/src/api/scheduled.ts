// SPDX-License-Identifier: AGPL-3.0-only

// A topic's scheduled messages (internal/api/native_scheduled.go).

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from './client.ts'
import type { Message } from './types.ts'

export const scheduledKey = (topic: string) => ['scheduled', topic.toLowerCase()] as const

export function useScheduled(topic: string, enabled: boolean) {
  return useQuery({
    queryKey: scheduledKey(topic),
    queryFn: ({ signal }) => api<{ messages: Message[] }>(`/topics/${encodeURIComponent(topic)}/scheduled`, { signal }),
    enabled,
    // What comes due, is scheduled or is cancelled elsewhere arrives as a
    // "scheduled" change (api/live.ts).
  })
}

export function useCancelScheduled(topic: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api<void>(`/topics/${encodeURIComponent(topic)}/scheduled/${encodeURIComponent(id)}`, { method: 'DELETE' }),
    onSettled: () => qc.invalidateQueries({ queryKey: scheduledKey(topic) }),
  })
}
