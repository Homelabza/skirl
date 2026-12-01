// SPDX-License-Identifier: AGPL-3.0-only

import { useRef } from 'react'
import { useScrolls } from '../lib/useScrolls.ts'

// What a command prints, as Help's "It prints" and a step's code box show
// it (docs/specs/P1.md, section 1, decision 6): it wraps at spaces only,
// each word whole; a word longer than the box scrolls, from the keyboard too.

/**
 * What a command prints, in a <pre>: each word a span that never breaks,
 * not even after a hyphen ("--data-dir", "ossec.conf.skirl-backup"), so a
 * line wraps only at a space; a box that scrolls is one the keyboard reaches.
 */
export function PrintedText({ text }: { text: string }) {
  const ref = useRef<HTMLPreElement>(null)
  const scrolls = useScrolls(ref)
  const parts = text.split(/(\s+)/).map((p, i) =>
    i % 2 === 1 || p === '' ? (
      p
    ) : (
      <span key={i} className="code-word">
        {p}
      </span>
    ),
  )
  return (
    <pre className="code" ref={ref} tabIndex={scrolls ? 0 : undefined}>
      {parts}
    </pre>
  )
}
