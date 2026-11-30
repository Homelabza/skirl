// SPDX-License-Identifier: AGPL-3.0-only

import { useEffect, useState } from 'react'

/** The current time, updated every minute (for "Today", clock times). */
export function useNow(everyMs = 60_000): Date {
  const [now, setNow] = useState(() => new Date())
  useEffect(() => {
    const t = setInterval(() => setNow(new Date()), everyMs)
    return () => clearInterval(t)
  }, [everyMs])
  return now
}
