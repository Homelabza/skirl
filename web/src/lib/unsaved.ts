// SPDX-License-Identifier: AGPL-3.0-only

/**
 * The one rule for every Save in the app: a form's Save is on only while
 * what it would save (next) differs from what is saved, so it is off as the
 * page opens, off again once saved, and off when the form is put back as it
 * was. It is off too while it saves, and while the form holds something it
 * cannot save. A form for something not saved yet (a new template) has
 * nothing saved: its Save waits for the name it is saved under. LeaveGuard
 * asks before leaving on the same condition.
 *
 * Compared as values, not as typed: "030" days is 30, a name with a space
 * after it is the name the server keeps. Keys in any order; a key whose
 * value is undefined is no key, as in JSON.
 */
export function unsaved(next: unknown, saved: unknown): boolean {
  return !alike(next, saved)
}

function alike(a: unknown, b: unknown): boolean {
  if (Object.is(a, b)) return true
  if (typeof a !== 'object' || typeof b !== 'object' || a === null || b === null) return false
  if (Array.isArray(a) || Array.isArray(b)) {
    return Array.isArray(a) && Array.isArray(b) && a.length === b.length && a.every((x, i) => alike(x, b[i]))
  }
  const x = a as Record<string, unknown>
  const y = b as Record<string, unknown>
  const keys = (o: Record<string, unknown>) => Object.keys(o).filter((k) => o[k] !== undefined)
  const kx = keys(x)
  return kx.length === keys(y).length && kx.every((k) => alike(x[k], y[k]))
}
