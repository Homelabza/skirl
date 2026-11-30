// SPDX-License-Identifier: AGPL-3.0-only

import { useEffect, useState } from 'react'
import { getTheme, setTheme, type Theme } from './theme.ts'

/** The chosen theme, kept in step across every switch on the page. */
export function useTheme(): [Theme, (t: Theme) => void] {
  const [theme, set] = useState<Theme>(getTheme)
  useEffect(() => {
    const on = () => set(getTheme())
    window.addEventListener('skirl-theme', on)
    return () => window.removeEventListener('skirl-theme', on)
  }, [])
  return [theme, setTheme]
}
