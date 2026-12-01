// SPDX-License-Identifier: AGPL-3.0-only

// One rule for every Save in the app (web/src/lib/unsaved.ts): a form's
// Save is off until what it would save differs from what is saved, and off
// again once it is saved or put back as it was. Admin → Settings' New
// topics and people, Attachments, Scheduled delivery and Pictures were on
// as their pages opened, and so were a topic's Settings, Quiet hours and a
// template of this server's own: a press saved what was saved again.
//
// A form's Save is a button whose name begins with Save ("Save", "Save
// address", "Save as template"). A question's answer that also saves, such
// as "Stay and save" in "Leave without saving?" or the proxy form's "Sign
// them out and save", begins with the answer, not with Save, and is never
// on a page just loaded: it is not counted. layout.spec.ts runs this on
// every route; its walk (confirmChecks.ts) checks every Save one press
// brings up the same way.

import type { Page } from '@playwright/test'

/** A form's Save, by its name. */
export const SAVE = /^Save\b/

/** In the page (page.evaluate): every Save shown is off. Self-contained. */
export function savesOn(): string[] {
  const out: string[] = []
  for (const b of document.querySelectorAll<HTMLButtonElement>('button')) {
    const name = (b.getAttribute('aria-label') || b.innerText || '').replace(/\s+/g, ' ').trim()
    if (!/^Save\b/.test(name) || b.getBoundingClientRect().width === 0 || b.disabled) continue
    const form = b.closest('form')?.getAttribute('aria-label')
    out.push(`"${name}"${form ? ` (${form})` : ''} is on with nothing changed`)
  }
  return out
}

type Change = {
  /** The field's label. */
  field: string
  /** A value of a text field that is a change. */
  to?: (was: string) => string
  /** The saved value written another way: no change, so Save stays off. */
  same?: (was: string) => string
}

/** A field of each page with a form, to change and put back (Diagnostics': adminChecks.ts). */
const CHANGES: Record<string, Change> = {
  '/admin/settings/topics-and-people': { field: 'Keep messages', to: (w) => String(Number(w) + 1), same: (w) => `0${w}` },
  '/admin/settings/attachments': { field: 'Largest file', to: (w) => String(Number(w) + 1) },
  '/admin/settings/scheduled': { field: 'Longest delay', to: (w) => String(Number(w) - 1), same: (w) => `${w} hours` },
  '/admin/settings/pictures': { field: 'Load pictures from other sites' },
  '/admin/settings/sign-in': { field: 'Lock after' },
  '/topics/alerts-uptime?tab=settings': { field: 'Name shown', to: (w) => `${w}x`, same: (w) => `${w} ` },
  '/settings/quiet-hours': { field: 'Still notify me from priority' },
  '/admin/templates/deploys': { field: 'Title', to: (w) => `${w}x` },
}

/**
 * A page just opened at path: every Save on it off; on a page with a form,
 * one field changed turns its Save on, and put back as it was (or written
 * another way) turns it off again. The page is left as it was.
 */
export async function saveProblems(page: Page, path: string): Promise<string[]> {
  const problems = (await page.evaluate(savesOn)).map((p) => `${path}: ${p}`)
  const c = CHANGES[path]
  if (!c) return problems
  const field = page.getByLabel(c.field, { exact: true })
  const save = page.getByRole('button', { name: SAVE })
  const is = async (on: boolean, when: string) => {
    if ((await save.isEnabled()) !== on) problems.push(`${path}: Save is ${on ? 'off' : 'on'} with "${c.field}" ${when}`)
  }
  const kind = await field.evaluate((el) => (el instanceof HTMLSelectElement ? 'select' : el instanceof HTMLInputElement && el.type === 'checkbox' ? 'checkbox' : 'text'))
  if (kind === 'checkbox') {
    await field.click()
    await is(true, 'changed')
    await field.click()
    await is(false, 'as saved')
    return problems
  }
  const was = await field.inputValue()
  const other = kind === 'select' ? await field.locator('option').evaluateAll((os, w) => os.map((o) => (o as HTMLOptionElement).value).find((v) => v !== w) ?? w, was) : (c.to?.(was) ?? `${was}x`)
  const set = (v: string) => (kind === 'select' ? field.selectOption(v).then(() => undefined) : field.fill(v))
  await set(other)
  await is(true, `changed to ${JSON.stringify(other)}`)
  if (c.same) {
    await set(c.same(was))
    await is(false, `${JSON.stringify(c.same(was))}, what is saved written another way`)
  }
  await set(was)
  await is(false, 'as saved')
  return problems
}
