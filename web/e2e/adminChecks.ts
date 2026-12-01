// SPDX-License-Identifier: AGPL-3.0-only

// Admin → Overview beside Admin → Diagnostics, and Diagnostics' own forms,
// as an admin sees them (the polish list before 1.0.0):
// - Overview's line draws the checks it names as their cards on
//   Diagnostics draw them: the same icon, and marked as a problem the same
//   way (it was a red cross for the Devices card's amber triangle). Both
//   come from statusLook (web/src/setup/serverChecks.ts).
// - "Save address" and "Save proxy settings" are off until something in
//   their form changes, and off again once it is as saved.

import { expect, type Page } from '@playwright/test'

/** The card each server check sits behind (SERVER_CHECKS in web/src/setup/serverChecks.ts), by the names Overview's line uses. */
const CARD: Record<string, string> = {
  Database: 'Database',
  'Trusted proxies': 'Live connection',
  'Push keys': 'Push',
  'Push services': 'Push',
  Devices: 'Devices',
  'Device sign-ins': 'Devices',
  Deliveries: 'Deliveries',
  'Admin tokens': 'Deliveries',
}
const RANK: Record<string, number> = { ok: 0, warning: 1, failed: 2 }

type Look = { icon: string; problem: boolean }
const iconOf = (cls: string | null) => /status-(ok|warning|failed)/.exec(cls ?? '')?.[1] ?? 'none'

/** Opens Diagnostics and Overview (open: goes to one and waits until it has drawn), and says where they disagree. */
export async function adminProblems(page: Page, open: (page: Page, path: string) => Promise<void>): Promise<string[]> {
  const problems: string[] = []
  await open(page, '/admin/diagnostics')
  const devices = page.locator('.diag-cards.is-checks .diag-card', { has: page.locator('.diag-card-label', { hasText: /^Devices$/ }) })
  await expect(devices.locator('.status-icon'), 'the Devices card, checked').toBeVisible()
  const cards: Record<string, Look> = {}
  for (const card of await page.locator('.diag-cards.is-checks .diag-card').all()) {
    const label = (await card.locator('.diag-card-label').innerText()).trim().replace(/\s+/g, ' ')
    const icon = (await card.locator('.status-icon').count()) ? iconOf(await card.locator('.status-icon').getAttribute('class')) : 'none'
    cards[label.toLowerCase()] = { icon, problem: (await card.getAttribute('class'))?.includes('is-problem') ?? false }
  }
  problems.push(...(await savesWaitForAChange(page)))

  await open(page, '/admin/overview')
  const line = page.locator('.overview-diag')
  await expect(line).not.toContainText('Checking the server…')
  const text = (await line.innerText()).replace(/\s+/g, ' ')
  const named = (/attention: ([^.]*)\./.exec(text)?.[1] ?? '').split(', ').filter(Boolean)
  // This Skirl's members have no device: the Devices card has something to say.
  if (!named.includes('Devices')) problems.push(`Overview's line names ${JSON.stringify(named)}, not Devices: "${text}"`)
  const looks = named.map((n) => cards[(CARD[n] ?? n).toLowerCase()] ?? { icon: `no card for ${n}`, problem: false })
  const want = looks.reduce<Look>((a, l) => (RANK[l.icon] > RANK[a.icon] ? l : a), { icon: 'ok', problem: false })
  const got = { icon: iconOf(await line.locator('.status-icon').getAttribute('class')), problem: (await line.getAttribute('class'))?.includes('is-problem') ?? false }
  if (got.icon !== want.icon || got.problem !== want.problem) {
    problems.push(`Overview's line is ${got.icon}${got.problem ? ', marked a problem' : ''} for ${named.join(', ')}; on Diagnostics ${named.map((n) => `${n} is ${cards[(CARD[n] ?? n).toLowerCase()]?.icon}`).join(', ')}${want.problem ? ', marked a problem' : ''}`)
  }
  return problems
}

/** Diagnostics' two forms: each Save off as the page opens, on once its form changes, off again when it is as it was. */
async function savesWaitForAChange(page: Page): Promise<string[]> {
  const problems: string[] = []
  const off = async (name: string, when: string) => {
    if (!(await page.getByRole('button', { name, exact: true }).isDisabled())) problems.push(`Diagnostics: "${name}" is on ${when}`)
  }
  const on = async (name: string, when: string) => {
    if (await page.getByRole('button', { name, exact: true }).isDisabled()) problems.push(`Diagnostics: "${name}" is off ${when}`)
  }
  await off('Save address', 'with nothing changed')
  await off('Save proxy settings', 'with nothing changed')
  const address = page.getByLabel('Public address')
  const was = await address.inputValue()
  await address.fill(`${was}x`)
  await on('Save address', 'with the address changed')
  await address.fill(was)
  await off('Save address', 'with the address as saved')
  const trusted = page.getByLabel('Trusted proxy addresses')
  const list = await trusted.inputValue()
  await trusted.fill(`${list}\n10.9.8.7`)
  await on('Save proxy settings', 'with an address added')
  // Spaces and empty lines are not addresses: nothing to save.
  await trusted.fill(`${list}\n\n`)
  await off('Save proxy settings', 'with only an empty line added')
  await trusted.fill(list)
  const proxy = page.getByRole('checkbox', { name: /behind a reverse proxy/ })
  await proxy.click()
  await on('Save proxy settings', 'with the proxy ticked otherwise')
  await proxy.click()
  await off('Save proxy settings', 'with everything as saved')
  return problems
}
