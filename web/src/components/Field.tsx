// SPDX-License-Identifier: AGPL-3.0-only

import { type ReactNode, useId } from 'react'

export type FieldProps = { id: string; 'aria-describedby'?: string }

type Props = { label: ReactNode; hint?: string; error?: string | null; className?: string; children: (p: FieldProps) => ReactNode }

/**
 * A label, its control and an optional hint. The hint is linked with
 * aria-describedby, so it is read after the control's name, not as part of it.
 * An error takes the hint's place, said as it appears; the control sets
 * aria-invalid itself. Labels are shown in capitals: what someone must type
 * as written goes in a <span className="literal">, which keeps its case.
 */
export function Field({ label, hint, error, className = '', children }: Props) {
  const id = useId()
  const hintId = `${id}-hint`
  const text = error || hint
  return (
    <div className={`field ${className}`}>
      <label className="field-label" htmlFor={id}>
        {label}
      </label>
      {children({ id, 'aria-describedby': text ? hintId : undefined })}
      {text && (
        <span className={error ? 'field-hint field-error' : 'field-hint'} id={hintId} aria-live={error ? 'polite' : undefined}>
          {text}
        </span>
      )}
    </div>
  )
}
