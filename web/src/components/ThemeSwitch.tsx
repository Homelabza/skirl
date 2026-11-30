// SPDX-License-Identifier: AGPL-3.0-only

import type { Theme } from '../lib/theme.ts'
import { useTheme } from '../lib/useTheme.ts'

const CHOICES: [Theme, string][] = [
  ['dark', 'Dark'],
  ['light', 'Light'],
  ['system', 'System'],
]

/** Dark, Light or System, as one segmented control. */
export function ThemeSwitch({ className = '' }: { className?: string }) {
  const [theme, choose] = useTheme()
  return (
    <div role="group" aria-label="Theme" className={`segmented ${className}`}>
      {CHOICES.map(([value, label]) => (
        <button key={value} type="button" aria-pressed={theme === value} onClick={() => choose(value)}>
          {label}
        </button>
      ))}
    </div>
  )
}
