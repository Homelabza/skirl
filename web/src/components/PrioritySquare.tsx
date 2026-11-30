// SPDX-License-Identifier: AGPL-3.0-only

import { effectivePriority, priorityLabel } from '../lib/priority.ts'

/**
 * The numbered priority square (docs/SPEC.md, section 11): 5 filled with
 * the urgent colour, 4 outlined in the accent, the others neutral. The
 * number and the label carry the meaning, never the colour alone.
 */
export function PrioritySquare({ priority }: { priority: number | undefined }) {
  const p = effectivePriority(priority)
  const label = priorityLabel(priority)
  return (
    <span className={`prio prio-${p}`} role="img" aria-label={label} title={label}>
      {p}
    </span>
  )
}
