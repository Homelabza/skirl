// SPDX-License-Identifier: AGPL-3.0-only

import { useAdminDevices, useLastDiagnostics } from '../api/setup.ts'
import { useNow } from '../lib/useNow.ts'
import { attentionCount, serverVerdict } from './serverChecks.ts'

/**
 * The Admin link's count: failing server checks plus people not receiving,
 * from the verdict Overview and Diagnostics show (serverChecks.ts). A run
 * too old to be current counts no failure (it is being checked again).
 */
export function useAdminCount(admin: boolean): number {
  // A count beside a link: refetched at the slower pace (api/spacing.ts).
  const last = useLastDiagnostics(admin, true)
  const devices = useAdminDevices(admin, true)
  const now = useNow(60_000)
  if (!admin) return 0
  return attentionCount(serverVerdict(last.data, devices.data?.not_receiving ?? 0, now))
}
