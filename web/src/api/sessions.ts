// SPDX-License-Identifier: AGPL-3.0-only

// Sessions and the lock after inactivity (docs/specs/SEC2.md): a person's
// own sessions and "Lock after", and an admin's view of someone's.

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from './client.ts'
import { keys } from './queries.ts'
import type { SessionInfo, SessionRow } from './types.ts'

export const sessionKeys = {
  own: ['sessions'] as const,
  of: (id: number) => ['admin', 'sessions', id] as const,
}

export function useSessions() {
  return useQuery({ queryKey: sessionKeys.own, queryFn: ({ signal }) => api<SessionRow[]>('/auth/sessions', { signal }) })
}

/** Ends one of the person's own sessions (and the devices it set up). */
export function useEndSession() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api<void>(`/auth/sessions/${encodeURIComponent(id)}`, { method: 'DELETE' }),
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: sessionKeys.own })
      void qc.invalidateQueries({ queryKey: ['devices'] })
    },
  })
}

/** The person's own "Lock after" (seconds; 0: the server's). */
export function useSetLock() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (lock_after: number) => api<SessionInfo>('/auth/lock', { method: 'PUT', body: { lock_after } }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: keys.me }),
  })
}

export function useUserSessions(id: number) {
  return useQuery({ queryKey: sessionKeys.of(id), queryFn: ({ signal }) => api<SessionRow[]>(`/users/${id}/sessions`, { signal }) })
}

export function useEndUserSession(userID: number) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api<void>(`/users/${userID}/sessions/${encodeURIComponent(id)}`, { method: 'DELETE' }),
    onSettled: () => void qc.invalidateQueries({ queryKey: sessionKeys.of(userID) }),
  })
}
