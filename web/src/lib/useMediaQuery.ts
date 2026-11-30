// SPDX-License-Identifier: AGPL-3.0-only

import { useSyncExternalStore } from 'react'

/** Whether a CSS media query matches now; follows changes. */
export function useMediaQuery(query: string): boolean {
  return useSyncExternalStore(
    (onChange) => {
      const m = window.matchMedia(query)
      m.addEventListener('change', onChange)
      return () => m.removeEventListener('change', onChange)
    },
    () => window.matchMedia(query).matches,
    () => false,
  )
}

/** The phone layout's breakpoint, as in the stylesheets. */
export const PHONE = '(max-width: 719.98px)'
