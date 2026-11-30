// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from 'vitest'
import { explainError, whereText } from './templateErrors.ts'

// The server's own messages (taken from a preview, docs/help/templates.md).
describe('a template error in words', () => {
  it('names the part and line of a parse error', () => {
    const x = explainError({ message: 'title: invalid request: could not parse template; template: :1: function "uppr" not defined', line: 1 })
    expect(x).toEqual({ part: 'Title', line: 1, column: undefined, reason: 'function "uppr" not defined' })
    expect(whereText(x)).toBe('In Title, line 1')
  })

  it('names the part, line and column of a failure while running', () => {
    const x = explainError({
      message: `invalid request: template execution failed; template preview (message): template: :2:10: executing "" at <.monitr.name>: can't read "name" of a missing value; use dig for optional fields`,
      line: 2,
      column: 10,
    })
    expect(x.part).toBe('Message')
    expect(x.reason).toBe(`can't read "name" of a missing value; use dig for optional fields`)
    expect(whereText(x)).toBe('In Message, line 2, column 10')
  })

  it('maps the parts to the labels of the editor', () => {
    expect(explainError({ message: 'click: invalid request: could not parse template; template: :1: unclosed action' }).part).toBe('Link')
    expect(explainError({ message: 'sequence_id: invalid request: could not parse template; template: :1: unexpected EOF' }).part).toBe('Sequence id')
  })

  it('keeps a message it cannot read whole', () => {
    const x = explainError({ message: 'invalid request: something else' })
    expect(x.part).toBeUndefined()
    expect(x.reason).toBe('something else')
    expect(whereText(x)).toBe('The template')
  })
})
