// SPDX-License-Identifier: AGPL-3.0-only

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from './client.ts'

/** A user's quiet hours (docs/specs/M6b.md, section 7). */
export type QuietHours = {
  enabled: boolean
  /** Local times, HH:MM. */
  from: string
  to: string
  /** The weekdays a period begins on: 0 Sunday … 6 Saturday. */
  days: number[]
  /** An IANA name; "" until saved. */
  timezone: string
  /** Still notify from this priority. */
  min_priority: number
}

const key = ['quiet-hours'] as const

export function useQuietHours() {
  return useQuery({ queryKey: key, queryFn: ({ signal }) => api<QuietHours>('/push/quiet-hours', { signal }) })
}

export function useSaveQuietHours() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (q: QuietHours) => api<QuietHours>('/push/quiet-hours', { method: 'PUT', body: q }),
    onSuccess: (q) => qc.setQueryData(key, q),
  })
}
