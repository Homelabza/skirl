// SPDX-License-Identifier: AGPL-3.0-only

import { useState } from 'react'

/**
 * Copies text; says "Copied" for a moment. Every Copy in the app is this
 * button, drawn one way, as the code boxes draw it: outlined and small
 * (docs/specs/P1.md, section 1). So it takes no class of its own
 * (tools/copyBoxes.test.ts, e2e/copyButtons.ts).
 */
export function CopyButton({ text, label = 'Copy' }: { text: string; label?: string }) {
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
    <button type="button" className="btn btn-outline btn-small" onClick={() => void copy()}>
      {copied ? 'Copied' : label}
    </button>
  )
}
