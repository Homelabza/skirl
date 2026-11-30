// SPDX-License-Identifier: AGPL-3.0-only

import { describe, expect, it } from 'vitest'
import { highlight, searchProblem, searchWords } from './highlight.ts'
import { errorText } from './errors.ts'
import { ApiError } from '../api/client.ts'

/** Renders marked parts as [part]. */
const show = (text: string, q: string) =>
  highlight(text, searchWords(q))
    .map((p) => (p.mark ? `[${p.text}]` : p.text))
    .join('')

describe('highlight', () => {
  it('marks whole words, case-insensitively', () => {
    expect(show('Nightly backup finished', 'backup finished')).toBe('Nightly [backup] [finished]')
    expect(show('BACKUP and Backup', 'finished backup')).toBe('[BACKUP] and [Backup]')
  })

  it('treats the last word as a prefix, the others as whole words', () => {
    expect(show('backups backed back', 'back')).toBe('[back]ups [back]ed [back]')
    expect(show('backups backed back', 'back x')).toBe('backups backed [back]')
  })

  it('ignores diacritics both ways', () => {
    expect(show('Café opened', 'cafe')).toBe('[Café] opened')
    expect(show('cafe opened', 'café')).toBe('[cafe] opened')
    expect(show('Ångström', 'angs')).toBe('[Ångs]tröm')
  })

  it('treats a word with punctuation inside as a phrase, as the search index does', () => {
    expect(show('pve-01 → offsite.', 'pve-01')).toBe('[pve-01] → offsite.')
    expect(show('tags: floppy_disk warning', 'floppy_disk')).toBe('tags: [floppy_disk] warning')
    expect(show('floppy and disk', 'floppy_disk')).toBe('floppy and disk') // not adjacent
    expect(show('He said "hello"', '"hello"')).toBe('He said "[hello]"')
    expect(show('title:secret', 'title:secret')).toBe('[title:secret]')
    expect(show('pve-01 pve-02', 'pve-0')).toBe('[pve-0]1 [pve-0]2') // the prefix is the phrase's end
  })

  it('does not mark inside words', () => {
    expect(show('subdisk disk', 'disk x')).toBe('subdisk [disk]')
  })

  it('marks nothing for no words, or words without letters', () => {
    expect(show('anything', '')).toBe('anything')
    expect(show('a * b', '*')).toBe('a * b')
    expect(highlight('', ['x'])).toEqual([])
  })

  it('keeps the text exactly as it was', () => {
    const text = '<img src=x onerror=alert(1)> 👍 Ünïcode'
    expect(
      highlight(text, ['img', 'unicode'])
        .map((p) => p.text)
        .join(''),
    ).toBe(text)
  })
})

// docs/specs/T3.md, item 7: the server refuses more than 8 words or 200
// bytes (400, 40098); the box says so first, and the refusal has its text.
describe('searchProblem', () => {
  it('passes what the server takes', () => {
    expect(searchProblem('')).toBeNull()
    expect(searchProblem('one two three four five six seven eight')).toBeNull()
    expect(searchProblem('x'.repeat(200))).toBeNull()
    expect(searchProblem('  spaced   out  ')).toBeNull()
  })

  it('says what is wrong with what it refuses', () => {
    expect(searchProblem('one two three four five six seven eight nine')).toBe('Search for up to 8 words.')
    expect(searchProblem('x'.repeat(201))).toBe('Search for up to 200 bytes of text.')
    // Bytes, as the server counts: 67 three-byte characters are 201.
    expect(searchProblem('€'.repeat(67))).toBe('Search for up to 200 bytes of text.')
    expect(searchProblem('€'.repeat(66))).toBeNull()
  })

  it("the server's refusal has words of its own", () => {
    const e = new ApiError(400, 40098, 'invalid request: search is limited to 8 words and 200 bytes', null)
    expect(errorText(e)).toBe('Search for up to 8 words and 200 bytes of text.')
  })
})
