// SPDX-License-Identifier: AGPL-3.0-only

// Admin → Diagnostics → Devices: the line beside the heading counts what
// the list below it shows. The P1 screenshot said "0 devices, 2 people"
// above two rows of "Chrome on macOS", Blocked: those rows are what each
// person's browser last reported, not devices, and the line counts them
// apart ("0 devices, 2 people, 2 browsers without notifications"). A
// device's row has its Skirl build; a row that is no device names the
// browser that reported, or says there is none yet.

import type { Page } from '@playwright/test'

/** Run in the page: what the line says against the list, and how many browser rows there were. */
function count(): { said: string; want: string; browsers: number } {
  const section = document.querySelector('section[aria-labelledby="devices-h"]')
  const rows = [...(section?.querySelectorAll('tbody tr') ?? [])]
  const cell = (tr: Element, label: string) => tr.querySelector(`td[data-label="${label}"]`)
  const isDevice = (tr: Element) => !!cell(tr, 'Skirl build')?.querySelector('.mono')
  const devices = rows.filter(isDevice).length
  const browsers = rows.filter((tr) => !isDevice(tr) && !/^No (device|browser) yet$/.test(cell(tr, 'Device')?.textContent?.trim() ?? '')).length
  const people = new Set(rows.map((tr) => cell(tr, 'Person')?.textContent?.trim())).size
  const n = (k: number, one: string, many: string) => `${k} ${k === 1 ? one : many}`
  const want = `${n(devices, 'device', 'devices')}, ${n(people, 'person', 'people')}${browsers ? `, ${n(browsers, 'browser', 'browsers')} without notifications` : ''}`
  return { said: section?.querySelector('.diag-bar .small')?.textContent?.trim() ?? '(no Devices list)', want, browsers }
}

/** Where the count beside Devices disagrees with its list; the layout test's seed has a browser that reported (its own, notifications blocked). */
export async function deviceCountProblems(page: Page): Promise<string[]> {
  const c = await page.evaluate(count)
  const problems = c.said === c.want ? [] : [`Diagnostics → Devices says "${c.said}", its list "${c.want}"`]
  if (c.browsers === 0) problems.push('Diagnostics → Devices: no row of a browser that reported, so its count went unchecked')
  return problems
}
