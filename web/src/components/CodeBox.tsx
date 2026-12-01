// SPDX-License-Identifier: AGPL-3.0-only

import { CopyButton } from './CopyButton.tsx'
import { PrintedText } from './Printed.tsx'

/**
 * A command in its own copy box, and what it prints shown apart from it,
 * with nothing to copy: a command is never in a sentence, so the sentence
 * is never pasted into a shell (web/tools/copyBoxes.test.ts). What it
 * prints wraps at spaces only, each word whole, as Help's "It prints" does.
 */
export function CodeBox({ text, language = 'sh', label, prints }: { text: string; language?: string; label?: string; prints?: string }) {
  return (
    <>
      <div className="code-block">
        <div className="code-head">
          <span className="mono dim">{language}</span>
          <CopyButton text={text} label="Copy" />
        </div>
        <pre className="code" aria-label={label} tabIndex={0}>
          {text}
        </pre>
      </div>
      {prints && (
        <div className="code-prints">
          <span className="code-prints-label">It prints</span>
          <PrintedText text={prints} />
        </div>
      )}
    </>
  )
}
