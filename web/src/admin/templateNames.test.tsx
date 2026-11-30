// SPDX-License-Identifier: AGPL-3.0-only

import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { renderToStaticMarkup } from 'react-dom/server'
import { MemoryRouter } from 'react-router'
import { describe, expect, it } from 'vitest'
import type { TemplateList } from '../api/templates.ts'
import type { Existing } from '../topic/captureTemplate.ts'
import { RenamedNote } from './AdminTemplates.tsx'
import { askBeforeSaving, namePattern, reservedText } from './templateNames.ts'

// docs/specs/T4.md, items 3 and 4: Admin → Templates → New template asks
// before saving over a template there already, as Save as template does,
// and refuses the built-ins' other names as it refuses "new"; what the
// upgrade renamed is noted until dismissed.

const existing: Existing[] = [
  { name: 'generic', builtin: true, custom: false, aliases: ['auto'] },
  { name: 'gitea', builtin: true, custom: false, aliases: ['forgejo'] },
  { name: 'github', builtin: true, custom: false, replaced: true } as Existing,
  { name: 'github', builtin: false, custom: true, replaces: true },
  { name: 'kuma', builtin: false, custom: true },
]

describe('a new template’s name', () => {
  it('refuses new, auto and forgejo, saying why, as the server does', () => {
    expect(reservedText('new', existing)).toBe('“new” is taken by the page for a new template; pick another name.')
    expect(reservedText('auto', existing)).toBe('“auto” is another name for the built-in generic; pick another name, or generic to replace it.')
    expect(reservedText('forgejo', existing)).toBe('“forgejo” is another name for the built-in gitea; pick another name, or gitea to replace it.')
    for (const ok of ['generic', 'auto-saved', 'newer', 'kuma']) expect(reservedText(ok, existing), ok).toBeNull()
  })

  it('has a pattern the browser checks the same way', () => {
    const re = new RegExp(`^(?:${namePattern(existing)})$`, 'v')
    for (const bad of ['new', 'auto', 'forgejo', 'Upper', '-x', 'a'.repeat(65)]) expect(re.test(bad), bad).toBe(false)
    for (const ok of ['auto-saved', 'forgejo-saved-2', 'newer', 'kuma', 'a'.repeat(64)]) expect(re.test(ok), ok).toBe(true)
  })
})

describe('saving', () => {
  const fresh = { isNew: true, builtin: false, name: '' }

  it('asks before a new one replaces a saved template, this server’s copy of a built-in, or a built-in', () => {
    expect(askBeforeSaving('kuma', fresh, existing)).toEqual({ kind: 'saved', name: 'kuma', ofBuiltin: false })
    expect(askBeforeSaving('github', fresh, existing)).toEqual({ kind: 'saved', name: 'github', ofBuiltin: true })
    expect(askBeforeSaving('generic', fresh, existing)).toEqual({ kind: 'builtin', name: 'generic' })
    // Started from a built-in (Start from), under its name: asked too.
    expect(askBeforeSaving('gitea', { isNew: true, builtin: true, name: '' }, existing)).toEqual({ kind: 'builtin', name: 'gitea' })
    expect(askBeforeSaving('mytool', fresh, existing)).toBeNull()
  })

  it('does not ask when a template saved here is saved under its own name', () => {
    expect(askBeforeSaving('kuma', { isNew: false, builtin: false, name: 'kuma' }, existing)).toBeNull()
    expect(askBeforeSaving('github', { isNew: false, builtin: true, name: 'github' }, existing)).toBeNull()
  })

  it('does not ask when Customise saves the copy under the built-in’s name, but does under another name in use', () => {
    const customise = { isNew: true, builtin: true, name: 'generic' }
    expect(askBeforeSaving('generic', customise, existing)).toBeNull()
    expect(askBeforeSaving('kuma', customise, existing)).toEqual({ kind: 'saved', name: 'kuma', ofBuiltin: false })
    expect(askBeforeSaving('gitea', customise, existing)).toEqual({ kind: 'builtin', name: 'gitea' })
  })
})

function renderNote(list: TemplateList) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } })
  qc.setQueryData(['admin', 'templates'], list)
  const html = renderToStaticMarkup(
    <QueryClientProvider client={qc}>
      <MemoryRouter>
        <RenamedNote />
      </MemoryRouter>
    </QueryClientProvider>,
  )
  return html.replace(/<[^>]+>/g, ' ').replace(/\s+/g, ' ').trim()
}

describe('the note of what the upgrade renamed', () => {
  it('lists each rename, says why and offers Dismiss', () => {
    const text = renderNote({ templates: [], renamed: [{ from: 'auto', to: 'auto-saved' }, { from: 'forgejo', to: 'forgejo-saved-2' }] })
    expect(text).toContain('Templates saved here were renamed when Skirl was upgraded:')
    expect(text).toContain('auto is now auto-saved')
    expect(text).toContain('forgejo is now forgejo-saved-2')
    expect(text).toContain('always mean the built-in templates generic and gitea now')
    expect(text).toContain('?template=auto-saved')
    expect(text).toContain('Dismiss for every admin')
  })

  it('is not there once dismissed', () => {
    expect(renderNote({ templates: [], renamed: [] })).toBe('')
    expect(renderNote({ templates: [] })).toBe('')
  })
})
