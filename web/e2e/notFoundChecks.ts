// SPDX-License-Identifier: AGPL-3.0-only

// An address Skirl has no page for (docs/specs/P1.md, section 1, decision
// 3): one page, wherever the address is and whoever asks, inside the
// frame once signed in, with a link to where the person most likely meant
// to go. Before, there were four: /no-such-page and a topic's address
// centred on a bare page, the admin console's in its frame with a list of
// its sections, and a member's "Admins only" at an admin address, without
// the app's frame. A member at an admin address now sees exactly what any
// missing address shows them (the API still refuses them, as before). A
// person signed out is asked to sign in first, and comes back to it.

import type { Page } from '@playwright/test'

type Shape = { frame: string; titles: string[]; links: string[]; text: string }

/** What the page shows, read inside it, with the address written ADDRESS. */
function shapeOf(address: string): Shape {
  const shown = (el: Element | null) => !!el && el.getBoundingClientRect().width > 0 && getComputedStyle(el).visibility !== 'hidden'
  const main = document.querySelector('main')
  const said = (s: string) => s.replace(/\s+/g, ' ').trim().split(address).join('ADDRESS')
  return {
    frame: shown(document.querySelector('nav.admin-nav')) ? 'admin' : shown(document.querySelector('nav.sidebar')) || shown(document.querySelector('nav.tabbar')) ? 'app' : 'none',
    titles: [...document.querySelectorAll('h1, h2, h3, [role="heading"]')].filter(shown).map((h) => `${h.tagName} ${said(h.textContent ?? '')}`),
    links: [...(main?.querySelectorAll('a[href]') ?? [])].map((a) => a.getAttribute('href') ?? ''),
    text: said(main?.innerText ?? ''),
  }
}

/** The missing addresses each person tries: where the page's first link goes, and the frame it is in. */
const VISITS = {
  admin: [
    ['/no-such-page', '/inbox', 'app'],
    ['/topics/alerts-uptime/no-such-page', '/topics/alerts-uptime', 'app'],
    ['/admin/no-such-page', '/admin/overview', 'admin'],
  ],
  // A member at admin addresses, existing ones and one that is not.
  member: [
    ['/no-such-page', '/inbox', 'app'],
    ['/admin/overview', '/inbox', 'app'],
    ['/admin/people', '/inbox', 'app'],
    ['/admin/no-such-page', '/inbox', 'app'],
  ],
} as const

/** The page, word for word, for an address whose likely place is likely. */
const said = (likely: string) =>
  `Nothing here Skirl has no page at ADDRESS. ${likely === '/inbox' ? 'Go to the inbox' : `The nearest page is ${likely}. Or go to the inbox.`}`

/**
 * Visits the missing addresses as who (open: goes to one and waits until it
 * has drawn; check: the layout test's checks), and says what is not the
 * one page.
 */
export async function notFoundProblems(
  page: Page,
  who: 'admin' | 'member' | 'signed out',
  open: (page: Page, path: string) => Promise<void>,
  check: (page: Page, where: string) => Promise<string[]>,
): Promise<string[]> {
  const problems: string[] = []
  if (who === 'signed out') {
    // Asked to sign in, and brought back to the address after.
    for (const path of ['/no-such-page', '/admin/overview']) {
      await open(page, path)
      const at = new URL(page.url())
      const title = await page.locator('h1').first().innerText()
      if (`${at.pathname}${at.search}` !== `/login?next=${encodeURIComponent(path)}` || title !== 'Sign in.') problems.push(`${path}, signed out: "${title}" at ${at.pathname}${at.search}, not the sign-in page that comes back to it`)
    }
    return problems
  }
  for (const [path, likely, frame] of VISITS[who]) {
    await open(page, path)
    const s = await page.evaluate(shapeOf, path)
    const where = `${path} as ${who}`
    if (s.frame !== frame) problems.push(`${where}: in the ${s.frame === 'none' ? 'bare page' : `${s.frame} frame`}, not the ${frame} frame`)
    // The frame's own headings aside (the sidebar has none), one title.
    if (s.titles.join() !== 'H1 Nothing here') problems.push(`${where}: its headings are ${JSON.stringify(s.titles)}, not one h1 "Nothing here"`)
    if (s.text !== said(likely)) problems.push(`${where}: "${s.text}", not "${said(likely)}"`)
    if (s.links[0] !== likely) problems.push(`${where}: its first link goes to ${s.links[0] ?? 'nothing'}, not ${likely}`)
    problems.push(...(await check(page, `${where} (not found)`)))
  }
  return problems
}
