// SPDX-License-Identifier: AGPL-3.0-only

import { type Existing, type Replacing, replacing } from '../topic/captureTemplate.ts'

// What the New template page says about a name (docs/specs/T4.md, items 3
// and 4), as Save as template does (docs/specs/T3.md, D11).

/** The names a template cannot have that the page knows of: new (its own address) and the built-ins' other names. */
export function reservedNames(existing: Existing[]): string[] {
  return ['new', ...existing.filter((t) => t.builtin).flatMap((t) => t.aliases ?? [])]
}

/**
 * Why a template cannot have this name, in the words the server refuses it
 * with (tmpl.ValidName), or null: "new" is the page's own address, and
 * auto and forgejo always mean the built-ins generic and gitea.
 */
export function reservedText(name: string, existing: Existing[]): string | null {
  if (name === 'new') return '“new” is taken by the page for a new template; pick another name.'
  const of = existing.find((t) => t.builtin && t.aliases?.includes(name))
  return of ? `“${name}” is another name for the built-in ${of.name}; pick another name, or ${of.name} to replace it.` : null
}

/** The Name field's pattern: the server's rule, without the reserved names. */
export function namePattern(existing: Existing[]): string {
  return `(?!(${reservedNames(existing).join('|')})$)[a-z0-9][a-z0-9_\\-]{0,63}`
}

/** What the editor is saving: a new template, a copy of a built-in under its name (Customise), or one saved here. */
export type Saving = { isNew: boolean; builtin: boolean; name: string }

/**
 * What saving under name would replace, so the page asks first; null saves
 * at once. Saving a template here under its own name does not ask, nor
 * does Customise under the built-in's name (the page said it replaces it);
 * anything else over a template there already does.
 */
export function askBeforeSaving(name: string, draft: Saving, existing: Existing[]): Replacing | null {
  if (!draft.isNew) return null
  const r = replacing(name, existing)
  if (r?.kind === 'builtin' && draft.builtin && draft.name === name) return null
  return r
}
