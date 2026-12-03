// SPDX-License-Identifier: AGPL-3.0-only

// The app's one QueryClient, made here so that the burst model
// (api/burst.test.ts) drives a client with the same defaults main.tsx uses.

import { QueryClient } from '@tanstack/react-query'

export function newQueryClient(): QueryClient {
  return new QueryClient({
    defaultOptions: {
      // No refetch on every focus: the event stream keeps pages current, and
      // a tab shown after a minute hidden refetches (api/live.ts).
      queries: { staleTime: 10_000, retry: 1, refetchOnWindowFocus: false },
    },
  })
}
