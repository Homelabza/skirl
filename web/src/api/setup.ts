// SPDX-License-Identifier: AGPL-3.0-only

// The setup wizard and the Diagnostics page (internal/api/native_setup.go,
// native_diagnostics.go).

import { queryOptions, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from './client.ts'
import { keys } from './queries.ts'
import { BACKGROUND } from './spacing.ts'
import type { AdminDevices, Delivery, DiagnosticsRun, DiagnosticsState, RecentDelivery, SetupSettings, SetupState } from './types.ts'

export const adminKeys = {
  diagnostics: ['admin', 'diagnostics'] as const,
  devices: ['admin', 'devices'] as const,
  recent: ['admin', 'recent'] as const,
}

/** Keeps the setup state's settings in step with an answer. */
function useSettingsUpdate() {
  const qc = useQueryClient()
  return (s: SetupSettings) =>
    qc.setQueryData<SetupState>(keys.setup, (st) => (st ? { ...st, settings: s, completed: s.completed_at !== 0, step: s.base_url.value ? 3 : 2 } : st))
}

export function useSaveAddress() {
  const update = useSettingsUpdate()
  return useMutation({
    mutationFn: (baseURL: string) => api<SetupSettings>('/setup/address', { method: 'PUT', body: { base_url: baseURL } }),
    onSuccess: update,
  })
}

export function useSaveProxy() {
  const update = useSettingsUpdate()
  return useMutation({
    mutationFn: (b: { enabled: boolean; trusted: string[]; confirm_public?: boolean }) => api<SetupSettings>('/setup/proxy', { method: 'PUT', body: b }),
    onSuccess: update,
  })
}

export function useSkip() {
  const update = useSettingsUpdate()
  return useMutation({
    mutationFn: (check: string) => api<SetupSettings>('/setup/skip', { method: 'POST', body: { check } }),
    onSuccess: update,
  })
}

export function useComplete() {
  const update = useSettingsUpdate()
  return useMutation({ mutationFn: () => api<SetupSettings>('/setup/complete', { method: 'POST' }), onSuccess: update })
}

/**
 * The last run of the server checks. Asking for one older than five
 * minutes starts a new run (running), whose end arrives as a
 * "diagnostics" change (api/live.ts).
 */
/** background: only for a count elsewhere (the Admin count; api/spacing.ts paces it slower). */
export const diagnosticsQuery = (enabled = true, background = false) =>
  queryOptions({
    queryKey: adminKeys.diagnostics,
    queryFn: ({ signal }) => api<DiagnosticsState>('/admin/diagnostics', { signal }),
    enabled,
    staleTime: 30_000,
    meta: background ? BACKGROUND : undefined,
  })

export function useLastDiagnostics(enabled = true, background = false) {
  return useQuery(diagnosticsQuery(enabled, background))
}

/** A run this old is not shown as current (internal/diagnostics.OldAfter). */
export const DIAGNOSTICS_OLD_AFTER = 30 * 60 * 1000

/** Whether a run is too old to show as current. */
export function isOld(run: DiagnosticsRun | null | undefined, now: number): boolean {
  return !!run && now - run.at * 1000 > DIAGNOSTICS_OLD_AFTER
}

export function useRunDiagnostics() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: () => api<DiagnosticsState>('/admin/diagnostics/run', { method: 'POST' }),
    onSuccess: (r) => qc.setQueryData(adminKeys.diagnostics, r),
  })
}

/** POST /admin/push/rotate-key: a new push key pair; devices move to it by themselves (SEC3 DEV3). */
export type Rotation = { public_key: string; moving: number; gone: number; rotated_at: number }

export function useRotatePushKey() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: () => api<Rotation>('/admin/push/rotate-key', { method: 'POST' }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: adminKeys.devices })
      void qc.invalidateQueries({ queryKey: adminKeys.diagnostics })
    },
  })
}

export const adminDevicesQuery = (enabled = true, background = false) =>
  queryOptions({ queryKey: adminKeys.devices, queryFn: ({ signal }) => api<AdminDevices>('/admin/devices', { signal }), enabled, meta: background ? BACKGROUND : undefined })

export function useAdminDevices(enabled = true, background = false) {
  return useQuery(adminDevicesQuery(enabled, background))
}

export const recentQuery = () => queryOptions({ queryKey: adminKeys.recent, queryFn: ({ signal }) => api<RecentDelivery[]>('/admin/deliveries/recent', { signal }) })

export function useRecentDeliveries() {
  return useQuery(recentQuery())
}

export function useAdminTestDevice() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: number) => api<Delivery>(`/admin/devices/${id}/test`, { method: 'POST' }),
    // The device's new state arrives as a "deliveries" change (api/live.ts).
    onSuccess: () => qc.invalidateQueries({ queryKey: adminKeys.devices }),
  })
}
