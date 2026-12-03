// SPDX-License-Identifier: AGPL-3.0-only

// Devices, the delivery log and per-topic push settings (/api/v1, M4).

import { queryOptions, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from './client.ts'
import { keys as baseKeys } from './queries.ts'
import { BACKGROUND } from './spacing.ts'
import type { Delivery, Device, PushKey, Topic } from './types.ts'

export const pushKeys = {
  devices: ['devices'] as const,
  deliveries: (id: string) => ['deliveries', id] as const,
  delivery: (id: number) => ['delivery', id] as const,
}

/** The server's push key and the worker build it serves. */
export function pushKey(): Promise<PushKey> {
  return api<PushKey>('/push/key')
}

/** How often a test being followed is fetched again, in case the live stream is down. */
const FOLLOW_EVERY = 2_000

/**
 * One delivery row (a test's), for its device's owner or an admin,
 * followed while follow says so of the row last fetched: each step
 * arrives as a "deliveries" change (api/live.ts), and it is fetched every
 * 2 seconds besides.
 */
export function useDelivery(id: number, follow: (last: Delivery | undefined) => boolean) {
  return useQuery({
    queryKey: pushKeys.delivery(id),
    queryFn: ({ signal }) => api<Delivery>(`/deliveries/${id}`, { signal }),
    enabled: id > 0,
    staleTime: 0,
    refetchInterval: (q) => (follow(q.state.data) ? FOLLOW_EVERY : false),
  })
}

/** background: this page shows the devices only as this browser's state (the notifications card, the sidebar). */
export const devicesQuery = (enabled = true, background = false) =>
  queryOptions({ queryKey: pushKeys.devices, queryFn: ({ signal }) => api<Device[]>('/devices', { signal }), enabled, meta: background ? BACKGROUND : undefined })

export function useDevices(enabled = true, background = false) {
  return useQuery(devicesQuery(enabled, background))
}

export function useRenameDevice() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, label }: { id: number; label: string }) => api<Device>(`/devices/${id}`, { method: 'PATCH', body: { label } }),
    onSettled: () => qc.invalidateQueries({ queryKey: pushKeys.devices }),
  })
}

export function useDeleteDevice() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: number) => api<void>(`/devices/${id}`, { method: 'DELETE' }),
    onSettled: () => qc.invalidateQueries({ queryKey: pushKeys.devices }),
  })
}

export function useTestDevice() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: number) => api<Delivery>(`/devices/${id}/test`, { method: 'POST' }),
    // The receipt comes from the service worker after this answer; it
    // arrives as a "deliveries" change (api/live.ts).
    onSettled: () => qc.invalidateQueries({ queryKey: pushKeys.devices }),
  })
}

/** The delivery log of one message, for the caller's own devices. */
export function useDeliveries(id: string, enabled: boolean) {
  return useQuery({
    queryKey: pushKeys.deliveries(id),
    queryFn: ({ signal }) => api<Delivery[]>(`/messages/${encodeURIComponent(id)}/deliveries`, { signal }),
    enabled,
    // Rows settle within seconds (sent, then received): each step arrives
    // as a "deliveries" change (api/live.ts).
  })
}

export function useSubscriptionPush(name: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: { muted_until?: number; min_priority?: number }) =>
      api<Topic>(`/topics/${encodeURIComponent(name)}/subscription`, { method: 'PATCH', body }),
    onSuccess: (t) => {
      qc.setQueryData(baseKeys.topic(name), t)
      void qc.invalidateQueries({ queryKey: baseKeys.topics })
    },
  })
}
