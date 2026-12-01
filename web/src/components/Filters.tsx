// SPDX-License-Identifier: AGPL-3.0-only

import type { FilterName } from '../lib/filters.ts'

const NAMES: [FilterName, string][] = [
  ['all', 'All'],
  ['unread', 'Unread'],
  ['urgent', 'Urgent'],
]

type Props = {
  value: FilterName
  onChange: (f: FilterName) => void
  /** Offer "Scheduled" (a topic's page, for those who may send there). */
  scheduled?: boolean
  onMarkAllRead?: () => void
  markAllDisabled?: boolean
}

export function Filters({ value, onChange, onMarkAllRead, markAllDisabled, scheduled }: Props) {
  const names: [FilterName, string][] = scheduled ? [...NAMES, ['scheduled', 'Scheduled']] : NAMES
  return (
    <div className="filters" role="group" aria-label="Show">
      {names.map(([name, label]) => (
        <button key={name} type="button" className="chip" aria-pressed={value === name} onClick={() => onChange(name)}>
          {label}
        </button>
      ))}
      {onMarkAllRead && (
        <button type="button" className="btn btn-outline mark-all" disabled={markAllDisabled} onClick={onMarkAllRead}>
          Mark all read
        </button>
      )}
    </div>
  )
}
