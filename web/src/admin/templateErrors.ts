// SPDX-License-Identifier: AGPL-3.0-only

// A template error in words (docs/specs/T1a.md, section 7): which part,
// which line and column, and the engine's own reason without its framing.
// The server names the part in its message ("title: …" when the text does
// not parse, "template preview (title): …" when it fails to run).

const LABELS: Record<string, string> = {
  title: 'Title',
  message: 'Message',
  priority: 'Priority',
  tags: 'Tags',
  click: 'Link',
  sequence_id: 'Sequence id',
  event: 'Event',
}

export type Explained = { part?: string; line?: number; column?: number; reason: string }

export function explainError(e: { message: string; line?: number; column?: number }): Explained {
  const m = e.message
  const key = /^([a-z_]+): /.exec(m)?.[1] ?? /\(([a-z_]+)\): template:/.exec(m)?.[1] ?? /\(([a-z_]+(?:\[\d+\]\.[a-z]+)?)\)/.exec(m)?.[1]
  const action = key ? /^actions\[(\d+)\]\.(label|url)$/.exec(key) : null
  const part = key ? (LABELS[key] ?? (action ? `Button ${Number(action[1]) + 1} ${action[2] === 'url' ? 'URL' : 'label'}` : undefined)) : undefined
  // The reason: after "template: :L:C: ", without "executing "…" at <…>: ".
  let reason = m.replace(/^[\s\S]*?template: [^:]*:\d+(?::\d+)?: /, '')
  reason = reason.replace(/^executing "[^"]*" at <[^>]*>: /, '')
  if (reason === m) reason = m.replace(/^[a-z_]+: /, '').replace(/^invalid request: /, '')
  return { part, line: e.line, column: e.column, reason }
}

/** "In Title, line 1, column 10" (or less, as known). */
export function whereText(x: Explained): string {
  const at = [x.part ? `In ${x.part}` : '', x.line ? `line ${x.line}` : '', x.column ? `column ${x.column}` : ''].filter(Boolean).join(', ')
  return at ? `${at.charAt(0).toUpperCase()}${at.slice(1)}` : 'The template'
}
