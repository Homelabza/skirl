// SPDX-License-Identifier: AGPL-3.0-only

import { useState } from 'react'

/** Copies text; says "Copied" for a moment. */
export function CopyButton({ text, label = 'Copy', className = 'btn btn-outline btn-small' }: { text: string; label?: string; className?: string }) {
  const [copied, setCopied] = useState(false)
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(text)
      setCopied(true)
      setTimeout(() => setCopied(false), 2000)
    } catch {
      /* no clipboard permission: the text is on screen to select */
    }
  }
  return (
    <button type="button" className={className} onClick={() => void copy()}>
      {copied ? 'Copied' : label}
    </button>
  )
}
