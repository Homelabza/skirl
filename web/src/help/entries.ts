// SPDX-License-Identifier: AGPL-3.0-only

import { check as CHECKS, route as ROUTES, settingsPage as SETTINGS_PAGES, status as STATUSES } from '../../../docs/help/map.json'
import { helpTarget } from './pages.ts'

// "Learn more" from the place in the app a help entry explains
// (docs/specs/T2.md, section 2): the help map (docs/help/map.json) says
// where each settings page, admin page, Diagnostics check and delivery
// status is explained, so a link and the map cannot disagree. Only these
// kinds of the map are read here, so only they are in the app.

const checks: Record<string, string> = CHECKS
const routes: Record<string, string> = ROUTES
const settingsPages: Record<string, string> = SETTINGS_PAGES
const statuses: Record<string, string> = STATUSES

/** A delivery's status, or its reason's own entry when there is one ("push service refused: 410" is "push service refused"). */
export function statusHelp(status: string, reason?: string | null): string | undefined {
  const own = reason ? (statuses[`reason/${reason}`] ?? statuses[`reason/${reason.replace(/: .*$/, '')}`]) : undefined
  return helpTarget(own || statuses[status])
}

/** A device's state (receiving, waiting, failing). */
export function deviceHelp(state: string): string | undefined {
  return helpTarget(statuses[`device/${state}`])
}

/** A Diagnostics check: the server's by its id, the browser's (the setup wizard's) as setup/<id>. */
export function checkHelp(id: string | undefined): string | undefined {
  return id ? helpTarget(checks[id] ?? checks[`setup/${id}`]) : undefined
}

/** A settings page: admin/<section> or user/<section>. */
export function settingsHelp(key: string): string | undefined {
  return helpTarget(settingsPages[key])
}

/** The page at this address, by the route it matches ("/admin/people", "/admin/templates/:name"). */
export function routeHelp(pathname: string): string | undefined {
  const path = pathname.replace(/\/+$/, '') || '/'
  if (routes[path]) return helpTarget(routes[path])
  for (const [pattern, target] of Object.entries(routes)) {
    const re = new RegExp(`^${pattern.replace(/:[a-z]+/g, '[^/]+')}$`)
    if (re.test(path)) return helpTarget(target)
  }
  return undefined
}
