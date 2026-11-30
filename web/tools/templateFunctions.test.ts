// SPDX-License-Identifier: AGPL-3.0-only

import { readFileSync } from 'node:fs'
import { describe, expect, it } from 'vitest'
import { findFunctions, parseReference } from '../src/admin/templateFunctions.ts'

const md = readFileSync(new URL('../../docs/help/template-functions.md', import.meta.url), 'utf8')

describe('the function reference, read for the editor', () => {
  const all = parseReference(md)

  it('has every function with what it does and an example', () => {
    expect(all.length).toBeGreaterThan(150)
    for (const f of all) {
      expect(f.what, f.name).not.toBe('')
      expect(f.example, f.name).toContain(f.name)
      expect(f.example, f.name).toMatch(/^\{\{|^[^`]/)
    }
    const upper = all.find((f) => f.name === 'upper')
    expect(upper?.group).toBe('Text')
    expect(upper?.example).toMatch(/^\{\{.*upper.*\}\}$/)
  })

  it('finds by name first, then by what a function does', () => {
    expect(findFunctions(all, 'trim').map((f) => f.name).slice(0, 4)).toEqual(['trim', 'trimAll', 'trimPrefix', 'trimSuffix'])
    expect(findFunctions(all, 'capitals').map((f) => f.name)).toContain('upper')
    expect(findFunctions(all, '')).toEqual([])
  })
})
