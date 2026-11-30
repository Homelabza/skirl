// SPDX-License-Identifier: AGPL-3.0-only

import { useSearchParams } from 'react-router'
import type { MessageFilter } from '../api/cache.ts'
import { URGENT_FROM } from './priority.ts'

/** scheduled: a topic's messages waiting for their time, for those who may send there. */
export type FilterName = 'all' | 'unread' | 'urgent' | 'scheduled'

/** The list filter, kept in the URL (?filter=unread|urgent|scheduled). */
export function useFilter(): [FilterName, (f: FilterName) => void] {
  const [params, setParams] = useSearchParams()
  const v = params.get('filter')
  const f: FilterName = v === 'unread' || v === 'urgent' || v === 'scheduled' ? v : 'all'
  const set = (next: FilterName) =>
    setParams(
      (p) => {
        if (next === 'all') p.delete('filter')
        else p.set('filter', next)
        return p
      },
      { replace: true },
    )
  return [f, set]
}

/** Urgent is priority 4 and 5, read or not. */
export function toFilter(f: FilterName, base: MessageFilter = {}): MessageFilter {
  if (f === 'unread') return { ...base, unread: true }
  if (f === 'urgent') return { ...base, minPriority: URGENT_FROM }
  return base
}
