// SPDX-License-Identifier: AGPL-3.0-only

import { type Dispatch, type SetStateAction, useState } from 'react'

/**
 * A form field's state that follows the server (docs/specs/T1a.md,
 * section 3): when the saved value changes elsewhere, the field takes it,
 * unless someone is editing it here (it differs from what was saved), so
 * an edit in progress is never overwritten.
 */
export function useSynced<T>(server: T): [T, Dispatch<SetStateAction<T>>] {
  const [value, setValue] = useState<T>(server)
  const [base, setBase] = useState<T>(server)
  if (!same(server, base)) {
    // Adjusting state while rendering, as React's docs show for state
    // that follows a prop.
    setBase(server)
    if (same(value, base)) setValue(server)
  }
  return [value, setValue]
}

function same(a: unknown, b: unknown): boolean {
  return a === b || JSON.stringify(a) === JSON.stringify(b)
}
